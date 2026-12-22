package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
)

// Startup is what the Main of speca, specp or specr gives Start: the
// command's name and identity, its help text, its flags, and how it answers
// --schema and a call that ends before it does any work.
type Startup struct {
	Tool, Identity, Usage string
	// Register adds the command's flags to fs.
	Register func(fs *flag.FlagSet)
	// Asked reports, once the flags are parsed, whether --version and
	// --schema were given.
	Asked func() (version, schema bool)
	// Describe is the document --schema prints, encoded by Encode, or by
	// EncodeJSON when Encode is nil.
	Describe func(fs *flag.FlagSet) SelfDescription
	Encode   func(v any) ([]byte, error)
	// Validate checks the parsed flags before any work; nil checks nothing.
	Validate func(fs *flag.FlagSet) error
	// Emit writes the envelope of a call that ends at start-up, which has no
	// result, and returns code.
	Emit func(run *Run, code int, failure *ErrorInfo) int
}

// Started is a command line Start parsed: the flags, the run the envelope is
// built from, and the one positional argument as SplitArgs gives it.
type Started struct {
	Flags *flag.FlagSet
	Run   *Run
	Arg   string
}

// Start parses argv the way every command of this repository starts. -h and
// a parse failure print the flag package's own output to stderr, and the
// failure a usage envelope too; --version prints the identity; --schema
// prints Describe; a failing Validate is a usage failure. Each of those ends
// the call: done is true and code is its exit code. Otherwise the command
// goes on with what Start parsed.
func Start(s Startup, argv []string, stdout, stderr io.Writer) (st Started, code int, done bool) {
	fs := flag.NewFlagSet(s.Tool, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), s.Usage)
		fs.PrintDefaults()
	}
	s.Register(fs)
	run := NewRun(s.Tool, s.Identity)

	var parseOut bytes.Buffer
	fs.SetOutput(&parseOut)
	arg, err := SplitArgs(fs, argv)
	fs.SetOutput(stderr)
	if err != nil {
		_, _ = io.Copy(stderr, &parseOut)
		if errors.Is(err, flag.ErrHelp) {
			return st, ExitOK, true
		}
		fmt.Fprintf(stderr, "%s: %v\n", s.Tool, err)
		return st, s.Emit(run, ExitUsage, UsageFailure(err, nil)), true
	}
	version, schema := s.Asked()
	if version {
		fmt.Fprintf(stdout, "%s %s\n", s.Tool, s.Identity)
		return st, ExitOK, true
	}
	if schema {
		encode := s.Encode
		if encode == nil {
			encode = EncodeJSON
		}
		b, err := encode(s.Describe(fs))
		if err != nil {
			return st, s.Emit(run, ExitFailed, &ErrorInfo{Stage: "schema", Category: "internal", Message: err.Error()}), true
		}
		_, _ = stdout.Write(b)
		return st, ExitOK, true
	}
	if s.Validate != nil {
		if err := s.Validate(fs); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", s.Tool, err)
			return st, s.Emit(run, ExitUsage, UsageFailure(err, nil)), true
		}
	}
	return Started{Flags: fs, Run: run, Arg: arg}, 0, false
}
