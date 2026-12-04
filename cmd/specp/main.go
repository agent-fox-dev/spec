// Command specp reads a PRD document, a NN-name.prd.json file of sections and
// items, and renders it as a Markdown PRD, or imports a Markdown PRD into one.
//
//	specp [flags] <file>
//	specp --import <file.md> [--force] [--dry-run]
//
// It takes exactly one input, the document, or with --import the Markdown PRD
// as the flag's value, and writes exactly one JSON object to stdout. It refuses a file that is not JSON or does not validate
// against prd.v1.json, naming every failing value by its JSON pointer. Its
// siblings are spec, which writes a package from an idea, specr, which renders
// one as Markdown, and speca, which reports a package's state and changes it.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agent-fox-dev/spec"
	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

const tool = "specp"

// docSuffix is how a document's name ends; it is how a tool tells a document
// from a Markdown PRD, and the render's name is derived from it.
const docSuffix = ".prd.json"

// maxProblems is how many schema failures a message lists before it says how
// many more there are: one wrong value can fail many branches of the schema,
// and the message has to stay readable.
const maxProblems = 20

// description is what --schema gives. The flags object of every command
// leaves out --schema and --version, so this sentence names them.
const description = "Reads a PRD document (NN-name.prd.json), refuses one that is not JSON or does not " +
	"validate against prd.v1.json, and renders it as a Markdown PRD; --render writes the render " +
	"beside the document; --check reports the document's checklist, three must lines and eleven should lines, " +
	"and whether it is ready for the spec step, and writes nothing. --import reads a Markdown PRD (NN-name.md) " +
	"into a document and writes it beside it as NN-name.prd.json, never over an existing one without --force. " +
	"--schema prints this description and " +
	"--version the build. " + cli.SiblingCommands

// inputDescription is what --schema says the one positional input may be.
const inputDescription = "Exactly one PRD document: a path to a file whose name ends in .prd.json. " +
	"With --import, none: the Markdown PRD is the flag's value."

const usage = `specp — read a PRD document and render it as Markdown, or import a Markdown PRD

` + cli.SiblingCommands + `

Usage:
  specp [flags] <file>
  specp --import <file.md> [--force] [--dry-run]

The file is a PRD document, NN-name.prd.json, that validates against
specification/schemas/prd.v1.json.

Forms:
  specp <file>                      read the document; the render is
                                    result.markdown
  specp <file> --render             write the render beside the document
                                    as NN-name.md
  specp <file> --render --dry-run   say whether --render would write it,
                                    and write nothing
  specp <file> --check [--dir <repo>] [--specs-dir <dir>]
                                    report the document's checklist and
                                    whether it is ready for the spec step,
                                    and write nothing
  specp --import <file.md> [--force] [--dry-run]
                                    read a Markdown PRD into a document and
                                    write it beside it as NN-name.prd.json;
                                    --dry-run gives it in result.document
                                    and writes nothing

--check reports fourteen lines in a fixed order, three must lines (intent,
no_open_decisions, ids_resolve) and eleven should lines, each with what it
is about when it did not pass; result.ready is true exactly when the must
lines passed. The document's file, prd and adr refs are looked up under
--dir (default the current directory), its spec refs in --specs-dir
(default $AF_SPEC_DIR, else <dir>/.specs) and its archive/, its package
refs in <dir>/go.mod; a url is never fetched. render_current compares NN-name.md
beside the document with its render.

--import reads the Markdown by its headings and list entries: the # title,
a section per ## heading, an item per ### area of Requirements and Verified
External API and per list entry of the other sections, each with an id
unique in the document. It infers no refs, covers, suggested marks or
authors, and writes no timestamps. It takes no positional file and combines
with --force and --dry-run only. It never overwrites an existing
NN-name.prd.json unless --force is given; importing a render over its
document with --force replaces the document and loses its ids and refs.

Output is one JSON object on stdout. --schema prints the flags and the shape
of the output as JSON Schema; --version prints the build.

Exit codes:
  0  read; with --check, checked, whatever the checklist says; with
     --import, imported
  1  failed: the file is not JSON or does not validate against prd.v1.json
     (every failing value is named by its JSON pointer), or the render or
     the imported document could not be written; with --import, the
     Markdown is empty, opens with frontmatter (---), has no # title before
     its first ## heading, or has a second # title (stage import, with the
     line)
  2  usage error — no file, a path that is no regular file, a name that does
     not end in .prd.json (with --import, in .md), a --dir that is no
     directory, a document that --import would overwrite without --force,
     or a flag that cannot hold, such as --check with --render or
     --dry-run, or --import with a positional file, --render, --check, --dir
     or --specs-dir. Nothing was read

Examples:
  specp docs/prd/10-keep-a-prd-as-a-document.prd.json
  specp docs/prd/10-keep-a-prd-as-a-document.prd.json --render
  specp docs/prd/10-keep-a-prd-as-a-document.prd.json --check --dir .
  specp --import docs/prd/10-keep-a-prd-as-a-document.md --dry-run
  specp --import docs/prd/10-keep-a-prd-as-a-document.md

Flags:
`

// options are specp's flags.
type options struct {
	render     bool
	dryRun     bool
	check      bool
	importFile string
	force      bool
	dir        string
	specsDir   string
	schema     bool
	version    bool
	// given are the flags the call named, by name: a flag left at its
	// default is not the same as one given its default.
	given map[string]bool
}

func (o *options) register(fs *flag.FlagSet) {
	fs.BoolVar(&o.render, "render", false, "write the render beside the document as NN-name.md, unless it already holds the same bytes")
	fs.BoolVar(&o.dryRun, "dry-run", false, "with --render: say whether the render would be written; with --import: give the document in result.document; and write nothing")
	fs.BoolVar(&o.check, "check", false, "report the document's checklist and whether it is ready for the spec step, and write nothing")
	fs.StringVar(&o.importFile, "import", "", "read the Markdown PRD at this path, NN-name.md, into a document and write it beside it as NN-name.prd.json")
	fs.BoolVar(&o.force, "force", false, "with --import: replace the document beside the Markdown PRD when there is one")
	fs.StringVar(&o.dir, "dir", ".", "the repository the document's refs are resolved against")
	fs.StringVar(&o.specsDir, "specs-dir", "", "where NN_name packages live, for a spec ref; default <dir>/"+afspec.DefaultSpecDirName+" or $"+afspec.SpecDirEnv)
	fs.BoolVar(&o.schema, "schema", false, "print the flags, the input and the output's JSON Schema as one JSON object, and exit")
	fs.BoolVar(&o.version, "version", false, "print the build identity and exit")
}

// validate refuses the flag values that cannot hold, before anything is
// read.
func (o *options) validate() error {
	// --check never writes and --render does, so a caller who wants both
	// runs both.
	if o.check && o.render {
		return errors.New("--check cannot be combined with --render: --check writes nothing; run specp --render on its own")
	}
	if o.check && o.dryRun {
		return errors.New("--check cannot be combined with --dry-run: --check writes nothing to begin with")
	}
	if o.given["import"] {
		// An import writes a new document; reading, rendering and checking
		// it are calls of their own, on the document it wrote (ADR 32).
		switch {
		case o.render:
			return errors.New("--import cannot be combined with --render: import first, then run specp <file> --render on the document it wrote")
		case o.check:
			return errors.New("--import cannot be combined with --check: import first, then run specp <file> --check on the document it wrote")
		case o.given["dir"] || o.given["specs-dir"]:
			return errors.New("--import cannot be combined with --dir or --specs-dir: an import resolves no refs")
		}
		return nil
	}
	if o.force {
		return errors.New("--force needs --import: only an import replaces a file that exists")
	}
	if o.dryRun && !o.render {
		return errors.New("--dry-run needs --render or --import: without them specp writes nothing to begin with")
	}
	return nil
}

// Result is specp's result. Its fields are the envelope package's PRDResult,
// which a program reading the output decodes into; the methods are what the
// shell asks of a result.
type Result struct {
	envelope.PRDResult
}

// Summary is the envelope's one sentence. With --render it leads with the
// render file's base name and what was done, since the envelope cuts a long
// summary short, and so does --import with the document's; with --check it
// says whether the document is ready.
func (r *Result) Summary() string {
	md := filepath.Base(r.RenderFile)
	switch {
	case r.Imported != "":
		return importSummary(r)
	case r.Ready != nil:
		return checkSummary(r)
	case r.Rendered == "":
		return fmt.Sprintf("specp: read %s, %s", r.File, r.Title)
	case r.DryRun:
		return fmt.Sprintf("specp: %s would be %s (dry run), %s", md, r.Rendered, r.Title)
	default:
		return fmt.Sprintf("specp: %s %s, %s", md, r.Rendered, r.Title)
	}
}

// Main parses argv, reads the document, and writes one envelope to stdout. It
// returns the exit code.
//
// Two paths are for a person and print text instead: --version, and
// -h/--help or a bare invocation, which print the help to stderr. A bare
// invocation also writes a usage envelope when stdout is not a terminal, so a
// program piping stdout still gets one object to parse.
func Main(argv []string, stdout, stderr io.Writer) int {
	var o options
	fs := flag.NewFlagSet(tool, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), usage)
		fs.PrintDefaults()
	}
	o.register(fs)
	run := cli.NewRun(tool, spec.Identity())

	var parseOut bytes.Buffer
	fs.SetOutput(&parseOut)
	file, err := cli.SplitArgs(fs, argv)
	fs.SetOutput(stderr)
	if err != nil {
		_, _ = io.Copy(stderr, &parseOut)
		if errors.Is(err, flag.ErrHelp) {
			return cli.ExitOK
		}
		fmt.Fprintf(stderr, "%s: %v\n", tool, err)
		return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(err, nil))
	}
	o.given = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { o.given[f.Name] = true })
	if o.version {
		fmt.Fprintf(stdout, "%s %s\n", tool, spec.Identity())
		return cli.ExitOK
	}
	if o.schema {
		b, err := cli.EncodeJSON(describe(fs))
		if err != nil {
			return emit(stdout, run, cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "schema", Category: "internal", Message: err.Error()})
		}
		_, _ = stdout.Write(b)
		return cli.ExitOK
	}
	if verr := o.validate(); verr != nil {
		fmt.Fprintf(stderr, "%s: %v\n", tool, verr)
		return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(verr, nil))
	}
	if o.given["import"] {
		if uerr := checkImport(o, file); uerr != nil {
			fmt.Fprintf(stderr, "%s: %v\n", tool, uerr)
			return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(uerr, nil))
		}
		code, result, failure := importMarkdown(o)
		return emit(stdout, run, code, result, failure)
	}
	if strings.TrimSpace(file) == "" {
		fs.Usage()
		if cli.IsTerminal(stdout) {
			return cli.ExitUsage
		}
		return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(errors.New(noInputMessage), nil))
	}
	if uerr := checkPath(file); uerr != nil {
		fmt.Fprintf(stderr, "%s: %v\n", tool, uerr)
		return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(uerr, nil))
	}
	// The roots are resolved in every form, so a --dir that is no directory
	// is refused before the document is read; only --check uses them.
	root, specsDir, rerr := cli.ResolveRoot(o.dir, o.specsDir)
	if rerr != nil {
		fmt.Fprintf(stderr, "%s: %v\n", tool, rerr)
		return emit(stdout, run, cli.ExitUsage, nil, cli.UsageFailure(rerr, nil))
	}

	code, result, failure := execute(file, o, root, specsDir)
	return emit(stdout, run, code, result, failure)
}

const noInputMessage = "no input: give a PRD document, a file whose name ends in " + docSuffix

// checkPath refuses a path that cannot be a document, before it is read: a
// name that does not end in .prd.json, a path that does not exist, and one
// that is no regular file.
func checkPath(file string) error {
	if !strings.HasSuffix(file, docSuffix) {
		return fmt.Errorf("%s is not a PRD document: its name must end in %s (NN-name%s)", file, docSuffix, docSuffix)
	}
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s does not exist: give the path of a PRD document, NN-name%s", file, docSuffix)
	case err != nil:
		return fmt.Errorf("%s cannot be examined (%v): give the path of a PRD document, NN-name%s", file, err, docSuffix)
	case info.IsDir():
		return fmt.Errorf("%s is a directory, not a file: give the path of a PRD document, NN-name%s", file, docSuffix)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file: give the path of a PRD document, NN-name%s", file, docSuffix)
	}
	return nil
}

// execute loads the document and renders it: into the result in the bare
// form, beside the document with --render. With --check it reports the
// document's checklist instead, against the repository root and the spec
// root.
func execute(file string, o options, root, specsDir string) (int, *Result, *cli.ErrorInfo) {
	doc, err := prddoc.Load(file)
	if err != nil {
		return cli.ExitFailed, nil, &cli.ErrorInfo{Stage: "load", Category: "input", Message: loadMessage(file, err)}
	}
	result := &Result{PRDResult: envelope.PRDResult{
		File:   file,
		ID:     doc.ID,
		Name:   doc.Name,
		Title:  doc.Title,
		Status: doc.Status,
	}}
	if o.check {
		checkDocument(result, doc, root, specsDir)
		return cli.ExitOK, result, nil
	}
	markdown := prddoc.Render(doc, filepath.Base(file))
	if !o.render {
		result.Markdown = markdown
		return cli.ExitOK, result, nil
	}
	if failure := placeRender(result, markdown, o.dryRun); failure != nil {
		return cli.ExitFailed, nil, failure
	}
	return cli.ExitOK, result, nil
}

// loadMessage says why the file was refused: not JSON, or every value that
// fails the schema by its pointer, at most maxProblems of them and then how
// many more there are.
func loadMessage(file string, err error) string {
	var le *prddoc.LoadError
	if !errors.As(err, &le) || len(le.Problems) == 0 {
		return err.Error()
	}
	shown := le.Problems[:min(len(le.Problems), maxProblems)]
	parts := make([]string, len(shown))
	for i, p := range shown {
		parts[i] = p.String()
	}
	count := fmt.Sprintf("%d errors", len(le.Problems))
	if len(le.Problems) == 1 {
		count = "1 error"
	}
	msg := fmt.Sprintf("%s does not follow prd.v1.json (%s): %s", file, count, strings.Join(parts, "; "))
	if more := len(le.Problems) - len(shown); more > 0 {
		msg += fmt.Sprintf("; and %d more", more)
	}
	return msg
}

// emit builds the envelope and writes it. A nil *Result is no result.
func emit(stdout io.Writer, run *cli.Run, code int, result *Result, failure *cli.ErrorInfo) int {
	var r any
	if result != nil {
		r = result
	}
	return cli.Emit(stdout, run.Envelope(code, r, failure))
}

// describe builds the self-description from the flag set and the Go types.
// It reads nothing else: no file, no environment.
func describe(fs *flag.FlagSet) cli.SelfDescription {
	return cli.SelfDescription{
		Tool:        tool,
		Description: description,
		Input: cli.SelfDescribeIn{
			Description: inputDescription,
			Examples:    []string{"docs/prd/10-keep-a-prd-as-a-document.prd.json"},
		},
		Flags: cli.FlagsDocument(fs, nil),
		// specp makes no model call and no forge write, and takes no
		// classified input, so those envelope fields never appear.
		Result: cli.EnvelopeDocument(Result{}, "side_effects", "input", "model", "usage"),
		ExitCodes: map[int]string{
			cli.ExitOK:     "read; with --check, checked, whatever the checklist says; with --import, imported",
			cli.ExitFailed: "failed: the file is not JSON or does not validate against prd.v1.json, the render or the imported document could not be written, or with --import the Markdown is empty, opens with frontmatter, or has no # title before its first ## heading or a second one; the stage is named in error",
			cli.ExitUsage:  "usage error: no file, a path that is no regular file, a name that does not end in .prd.json (with --import, in .md), a --dir that is no directory, a document that --import would overwrite without --force, or a flag that cannot hold, such as --check with --render or --dry-run; nothing was read",
		},
	}
}

func main() {
	os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr))
}
