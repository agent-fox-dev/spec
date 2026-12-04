package prddoc

import (
	"strconv"
	"strings"
)

// requiredModules reads the require directives of a go.mod and returns each
// required module as path@version: the single-line form and the block form,
// indirect ones included, since the comment that marks them is dropped. Every
// other directive is skipped, replace among them: the checklist compares what
// the module requires, and a replace only says where that code comes from.
// It reads the file's lines with the standard library rather than a go.mod
// parser, which would be a dependency for one directive.
func requiredModules(data []byte) map[string]bool {
	required := map[string]bool{}
	inBlock := false
	for line := range strings.SplitSeq(string(data), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		switch {
		case len(fields) == 0:
		case inBlock:
			if fields[0] == ")" {
				inBlock = false
				continue
			}
			addRequire(required, fields)
		case fields[0] == "require" && len(fields) == 2 && fields[1] == "(", fields[0] == "require(" && len(fields) == 1:
			inBlock = true
		case fields[0] == "require":
			addRequire(required, fields[1:])
		}
	}
	return required
}

// addRequire adds the module path and version of a require line's fields,
// either of which go.mod may quote.
func addRequire(required map[string]bool, fields []string) {
	if len(fields) < 2 {
		return
	}
	required[unquote(fields[0])+"@"+unquote(fields[1])] = true
}

// unquote is s without the quotes go.mod allows around a path or a version.
func unquote(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}
