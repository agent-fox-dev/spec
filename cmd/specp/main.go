// Command specp reads a PRD document, a NN-name.prd.json file of sections and
// items, and renders it as a Markdown PRD.
//
//	specp [flags] <file>
//
// It takes exactly one input, the document, and writes exactly one JSON
// object to stdout. It refuses a file that is not JSON or does not validate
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
	"beside the document. --schema prints this description and --version the build. " + cli.SiblingCommands

// inputDescription is what --schema says the one positional input may be.
const inputDescription = "Exactly one PRD document: a path to a file whose name ends in .prd.json."

const usage = `specp — read a PRD document and render it as Markdown

` + cli.SiblingCommands + `

Usage:
  specp [flags] <file>

The file is a PRD document, NN-name.prd.json, that validates against
specification/schemas/prd.v1.json.

Forms:
  specp <file>                      read the document; the render is
                                    result.markdown
  specp <file> --render             write the render beside the document
                                    as NN-name.md
  specp <file> --render --dry-run   say whether --render would write it,
                                    and write nothing

Output is one JSON object on stdout. --schema prints the flags and the shape
of the output as JSON Schema; --version prints the build.

Exit codes:
  0  read
  1  failed: the file is not JSON or does not validate against prd.v1.json
     (every failing value is named by its JSON pointer), or the render could
     not be written
  2  usage error — no file, a path that is no regular file, a name that does
     not end in .prd.json, or a flag that cannot hold. Nothing was read

Examples:
  specp docs/prd/10-keep-a-prd-as-a-document.prd.json
  specp docs/prd/10-keep-a-prd-as-a-document.prd.json --render

Flags:
`

// options are specp's flags.
type options struct {
	render  bool
	dryRun  bool
	schema  bool
	version bool
}

func (o *options) register(fs *flag.FlagSet) {
	fs.BoolVar(&o.render, "render", false, "write the render beside the document as NN-name.md, unless it already holds the same bytes")
	fs.BoolVar(&o.dryRun, "dry-run", false, "with --render: say whether the render would be written, and write nothing")
	fs.BoolVar(&o.schema, "schema", false, "print the flags, the input and the output's JSON Schema as one JSON object, and exit")
	fs.BoolVar(&o.version, "version", false, "print the build identity and exit")
}

// validate refuses the flag values that cannot hold, before anything is
// read.
func (o *options) validate() error {
	if o.dryRun && !o.render {
		return errors.New("--dry-run needs --render: without --render specp writes nothing to begin with")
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
// summary short.
func (r *Result) Summary() string {
	md := filepath.Base(r.RenderFile)
	switch {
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

	code, result, failure := execute(file, o)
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
// form, beside the document with --render.
func execute(file string, o options) (int, *Result, *cli.ErrorInfo) {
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
			cli.ExitOK:     "read",
			cli.ExitFailed: "failed: the file is not JSON or does not validate against prd.v1.json, or the render could not be written; the stage is named in error",
			cli.ExitUsage:  "usage error: no file, a path that is no regular file, a name that does not end in .prd.json, or a flag that cannot hold; nothing was read",
		},
	}
}

func main() {
	os.Exit(Main(os.Args[1:], os.Stdout, os.Stderr))
}
