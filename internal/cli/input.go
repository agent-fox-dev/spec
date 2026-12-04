package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/agent-fox-dev/aflib/issuex"
	"github.com/agent-fox-dev/spec/prddoc"
)

// SourceKind is what the single argument turned out to be.
//
// spec takes exactly one input and it is one of these five.
// The classification is done here, in Go, and never delegated to a model:
// it decides whether a network call happens at all, which is a decision an
// operator must be able to audit without reading a transcript; a wrong guess
// costs a round trip and a spec written about the wrong thing; and the rules
// are dull — "does this path exist on disk" is not a judgement call.
type SourceKind string

const (
	// KindText is literal text given on the command line.
	KindText SourceKind = "text"
	// KindFile is a readable regular file whose contents are the input.
	KindFile SourceKind = "file"
	// KindStdin is the input piped in, selected with the argument "-".
	KindStdin SourceKind = "stdin"
	// KindIssue is an issue or pull/merge request on any supported forge.
	KindIssue SourceKind = "issue"
	// KindPRD is a PRD document, a file named NN-name.prd.json: the body is
	// its render, and the document itself is kept beside it.
	KindPRD SourceKind = "prd"
)

func (k SourceKind) String() string { return string(k) }

// MaxInputBytes bounds what one input can contribute to a prompt. A 40MB log
// pasted at a coding agent is a bill, not an input, and truncating here —
// deterministically, at a line boundary, with a visible marker — is better
// than discovering the context window at request time.
const MaxInputBytes = 256 << 10

// Input is the classified argument: the text, plus where it came from.
type Input struct {
	Kind SourceKind
	// Origin is the path, the URL, or "argument"/"stdin".
	Origin string
	// Body is the text the tool works from, already truncated to
	// MaxInputBytes.
	Body string
	// Context is the rendered additional context block from --context flags.
	Context string
	// Truncated reports that Body is shorter than the source.
	Truncated bool
	// CommentsTruncated reports that an issue has more comments than the
	// forge client read.
	CommentsTruncated bool

	// Issue is set for KindIssue: the reference and the thread it was read
	// from. It is what lets a tool comment back on the issue it was given.
	Issue  *issuex.IssueRef
	Thread *issuex.IssueThread

	// Document is set for KindPRD: the document as it was loaded, of which
	// Body is the render.
	Document *prddoc.Document
}

// NoInputMessage names the four accepted input shapes for an empty or missing input.
const NoInputMessage = "no input: give a report, a file path, a GitHub or GitLab issue URL, or - to read stdin"

// ErrNoInput is an empty or missing input. A program cannot block on a
// conversational turn waiting for one: it exits with a usage error before a
// token is spent.
var ErrNoInput = errors.New("no input given")

// Resolve classifies arg and loads it.
//
// The order is deliberate. "-" is stdin, unambiguously. An issue URL is
// recognized before the filesystem is touched, so a URL is never stat'ed. A
// regular file whose name ends in .prd.json is a PRD document, and one that
// does not load is an error, not a file read as text. Any other path that
// exists and is a regular file is read. Everything else is text —
// including a path that does not exist, because "the widget/ package panics"
// is a plausible thing to say and refusing it as a missing file would be
// wrong. A text argument that is shaped like a path, though, is called out
// with a high-severity input_looks_like_path warning on run; a nil run
// records nothing.
func Resolve(ctx context.Context, arg string, stdin io.Reader, forge issuex.Client, run *Run) (Input, error) {
	arg = strings.TrimSpace(arg)
	switch {
	case arg == "":
		return Input{}, ErrNoInput

	case arg == "-":
		return readStdin(stdin)
	}

	if ref, ok := issuex.ReadEnv().ParseIssueURL(arg); ok {
		return resolveIssue(ctx, ref, forge)
	}
	if isDocumentPath(arg) {
		return readDocument(arg)
	}
	if body, cut, ok, err := readIfFile(arg); err != nil {
		return Input{}, err
	} else if ok {
		return Input{Kind: KindFile, Origin: filepath.Clean(arg), Body: body, Truncated: cut}, nil
	}
	if looksLikePath(arg) {
		if _, err := os.Stat(arg); err != nil {
			run.Warn(WarnInputLooksLikePath, "high",
				"the input %q looks like a file path but nothing exists there; it was read as text", arg)
		}
	}
	body, cut := Truncate(arg)
	return Input{Kind: KindText, Origin: "argument", Body: body, Truncated: cut}, nil
}

// readStdin reads the piped input, bounded at MaxInputBytes.
func readStdin(stdin io.Reader) (Input, error) {
	b, err := io.ReadAll(io.LimitReader(stdin, MaxInputBytes+1))
	if err != nil {
		return Input{}, fmt.Errorf("reading stdin: %w", err)
	}
	body, cut := Truncate(string(b))
	if strings.TrimSpace(body) == "" {
		return Input{}, ErrNoInput
	}
	return Input{Kind: KindStdin, Origin: "stdin", Body: body, Truncated: cut}, nil
}

// ResolveForced loads arg as the given kind instead of guessing, for
// --input-kind. It skips Resolve's auto-classification entirely
// rather than running it and checking the outcome, so nothing is fetched or
// read on the way to a refusal. Every mismatch is a *UsageError, which the
// shell turns into exit 2 before a model is resolved.
//
//   - file: the argument must stat as a regular file; a missing path and a
//     directory are refused by name, before Resolve's file-vs-text fallback.
//     A file named *.prd.json is read as plain text, as the flag says.
//   - prd: the argument must stat as a regular file, refused as for file,
//     and is then loaded as a PRD document; a file that does not load is not
//     a mismatch of the flag but an input that cannot be read, so it is a
//     plain error.
//   - text: the argument is the body, verbatim: no file, URL or path-shape
//     check, and no warning.
//   - issue: the argument must parse as a forge issue or pull-request URL,
//     checked before any HTTP request.
//   - stdin: the argument must be exactly "-".
func ResolveForced(ctx context.Context, kind, arg string, stdin io.Reader, forge issuex.Client) (Input, error) {
	switch SourceKind(kind) {
	case KindText:
		if strings.TrimSpace(arg) == "" {
			return Input{}, ErrNoInput
		}
		body, cut := Truncate(arg)
		return Input{Kind: KindText, Origin: "argument", Body: body, Truncated: cut}, nil

	case KindPRD:
		path := strings.TrimSpace(arg)
		if path == "" {
			return Input{}, ErrNoInput
		}
		if err := forcedRegularFile(KindPRD, path); err != nil {
			return Input{}, err
		}
		return readDocument(path)

	case KindFile:
		path := strings.TrimSpace(arg)
		if path == "" {
			return Input{}, ErrNoInput
		}
		if err := forcedRegularFile(KindFile, path); err != nil {
			return Input{}, err
		}
		body, cut, ok, err := readIfFile(path)
		if err != nil {
			return Input{}, Usagef("--input-kind file: %v", err)
		}
		if !ok {
			return Input{}, Usagef("--input-kind file: %s is not a readable regular file", path)
		}
		return Input{Kind: KindFile, Origin: filepath.Clean(path), Body: body, Truncated: cut}, nil

	case KindIssue:
		ref, ok := issuex.ReadEnv().ParseIssueURL(arg)
		if !ok {
			return Input{}, Usagef("--input-kind issue: %q is not a GitHub or GitLab issue or pull-request URL", strings.TrimSpace(arg))
		}
		return resolveIssue(ctx, ref, forge)

	case KindStdin:
		if strings.TrimSpace(arg) != "-" {
			return Input{}, Usagef("--input-kind stdin: the argument must be \"-\", got %q", strings.TrimSpace(arg))
		}
		return readStdin(stdin)
	}
	return Input{}, Usagef("--input-kind must be one of %q, %q, %q, %q or %q, got %q",
		KindFile, KindPRD, KindText, KindIssue, KindStdin, kind)
}

// forcedRegularFile refuses, as a usage error naming the kind, a path given
// under --input-kind that is not a regular file: a missing path, a directory
// or anything else.
func forcedRegularFile(kind SourceKind, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Usagef("--input-kind %s: %s does not exist", kind, path)
		}
		return Usagef("--input-kind %s: %s cannot be read: %v", kind, path, err)
	}
	if info.IsDir() {
		return Usagef("--input-kind %s: %s is a directory, not a file", kind, path)
	}
	if !info.Mode().IsRegular() {
		return Usagef("--input-kind %s: %s is not a regular file", kind, path)
	}
	return nil
}

// documentSuffix is how a PRD document's name ends.
const documentSuffix = ".prd.json"

// isDocumentPath reports whether arg names a regular file whose name says it
// is a PRD document.
func isDocumentPath(arg string) bool {
	if !strings.HasSuffix(arg, documentSuffix) || strings.ContainsAny(arg, "\n") {
		return false
	}
	info, err := os.Stat(arg)
	return err == nil && info.Mode().IsRegular()
}

// readDocument loads the PRD document at path. The file is read whole: the
// input bound applies to the render, which is what a model reads, and a
// document carries data, x- keys among it, that the render leaves out. A
// file that does not load is refused in the words specp uses for it.
func readDocument(path string) (Input, error) {
	doc, err := prddoc.Load(path)
	if err != nil {
		return Input{}, errors.New(prddoc.LoadMessage(err))
	}
	origin := filepath.Clean(path)
	body, cut := Truncate(prddoc.Render(doc, filepath.Base(origin)))
	return Input{Kind: KindPRD, Origin: origin, Body: body, Truncated: cut, Document: doc}, nil
}

// extensionSuffix matches the short alphanumeric suffix of a file name.
var extensionSuffix = regexp.MustCompile(`\.[A-Za-z0-9]{1,6}$`)

// looksLikePath reports whether arg is shaped like a path a person could
// have mistyped: one line, no whitespace, and either a slash or a short
// extension. Prose almost always has a space; a bare word has neither.
func looksLikePath(arg string) bool {
	if arg == "" || strings.ContainsFunc(arg, unicode.IsSpace) {
		return false
	}
	return strings.Contains(arg, "/") || extensionSuffix.MatchString(arg)
}

// readIfFile reports whether arg names a readable regular file and returns
// its contents when it does. A path that exists but is a directory is not an
// error: it falls through to the text branch, because "src/" is a plausible
// thing to name in a bug report.
func readIfFile(arg string) (body string, truncated, ok bool, err error) {
	if strings.ContainsAny(arg, "\n") {
		return "", false, false, nil // multi-line input is a report, not a path
	}
	info, statErr := os.Stat(arg)
	if statErr != nil || !info.Mode().IsRegular() {
		return "", false, false, nil
	}
	f, openErr := os.Open(arg)
	if openErr != nil {
		return "", false, false, fmt.Errorf("reading %s: %w", arg, openErr)
	}
	defer func() { _ = f.Close() }()
	b, readErr := io.ReadAll(io.LimitReader(f, MaxInputBytes+1))
	if readErr != nil {
		return "", false, false, fmt.Errorf("reading %s: %w", arg, readErr)
	}
	body, truncated = Truncate(string(b))
	return body, truncated, true, nil
}

// resolveIssue renders an issue and its comments as one input document.
//
// The comments are included because the useful part of a report usually is
// not in the opening post — it is in the third reply, where someone pasted
// the traceback.
func resolveIssue(ctx context.Context, ref issuex.IssueRef, forge issuex.Client) (Input, error) {
	if forge == nil {
		return Input{}, fmt.Errorf("cannot read issue: no forge client configured")
	}
	thread, err := forge.ReadIssue(ctx, ref)
	if err != nil {
		if issuex.IsNotFound(err) && !forge.Authenticated() {
			return Input{}, fmt.Errorf("reading issue %s: repository or issue may be private and require credentials: %w", ref, err)
		}
		return Input{}, err
	}
	// ReadIssue gives the first page of comments; the rest of what is read
	// follows it. A later page that fails leaves the comments before it.
	for page := 1; thread.CommentsNext != "" && page < maxCommentPages; page++ {
		l, err := forge.ListComments(ctx, ref, issuex.Page{Size: commentPageSize, Position: thread.CommentsNext})
		if err != nil {
			thread.CommentsErr = err
			break
		}
		thread.Comments = append(thread.Comments, l.Items...)
		thread.CommentsNext = l.Next
	}
	ref.IsPullRequest = ref.IsPullRequest || thread.Issue.IsPR

	body, cut := Truncate(RenderThread(ref, thread))
	return Input{
		Kind:      KindIssue,
		Origin:    ref.URL(),
		Body:      body,
		Truncated: cut,
		// A fixed number of comment pages is read; more comments than that
		// is not the byte bound, and is reported apart.
		CommentsTruncated: thread.CommentsNext != "",
		Issue:             &ref,
		Thread:            &thread,
	}, nil
}

// An issue's comments are read in pages of commentPageSize, the size
// ReadIssue's own first page has, up to maxCommentPages of them.
const (
	commentPageSize = 100
	maxCommentPages = 5
)

// RenderThread flattens an issue and its comments into the text a model
// reads. It is a pure function so two runs on the same thread produce the
// same prompt, which is what lets a provider's cache prefix survive.
func RenderThread(ref issuex.IssueRef, t issuex.IssueThread) string {
	var b strings.Builder
	kind := "issue"
	if ref.IsPullRequest {
		kind = "pull request"
	}
	var brand string
	host := strings.ToLower(ref.Repo.Host)
	switch {
	case strings.Contains(host, "gitlab"):
		brand = "GitLab"
	case strings.Contains(host, "github") || host == "":
		brand = "GitHub"
	default:
		brand = "Forge"
	}
	fmt.Fprintf(&b, "%s %s %s (state: %s)\n", brand, kind, ref, t.Issue.State)
	fmt.Fprintf(&b, "Title: %s\n", t.Issue.Title)
	fmt.Fprintf(&b, "Author: %s\n", t.Issue.Author.Login)
	if len(t.Issue.Labels) > 0 {
		fmt.Fprintf(&b, "Labels: %s\n", strings.Join(t.Issue.Labels, ", "))
	}
	fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(t.Issue.Body))
	for _, c := range t.Comments {
		fmt.Fprintf(&b, "\n--- comment by %s ---\n%s\n", c.User.Login, strings.TrimSpace(c.Body))
	}
	if t.CommentsNext != "" {
		b.WriteString("\n[... further comments not read ...]\n")
	}
	return b.String()
}

// Truncate cuts at a line boundary and says so, because an input that ends
// mid-stack-trace with no marker reads to a model as a complete stack trace
// that simply had no more frames.
//
// The marker counts against the bound, so what is cut is never longer than
// MaxInputBytes.
func Truncate(s string) (string, bool) {
	if len(s) <= MaxInputBytes {
		return s, false
	}
	marker := "\n\n[... truncated at " + strconv.Itoa(MaxInputBytes) + " bytes ...]"
	cut := s[:MaxInputBytes-len(marker)]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	return cut + marker, true
}
