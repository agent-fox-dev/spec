// Package codeindex builds a run's code-search index. It is apart from
// agentrun so that only the command that searches code links the index
// builder: the commands that read and write spec packages start on every
// call an agent makes, and the builder's package initialisation is most of
// what such a start would cost.
package codeindex

import (
	"github.com/agent-fox-dev/agentkit-go/codesearch"
	"github.com/agent-fox-dev/agentkit-go/tools"
	"github.com/agent-fox-dev/agentkit-go/workspace"
)

// NewIndex builds the run's code-search index. Creating it does not read the
// tree: AgentKit indexes it on the first code_search call. It is a variable
// so a test can stand in for codesearch.New.
var NewIndex = func(ws *workspace.Workspace) (tools.Index, error) {
	return codesearch.New(ws, codesearch.Options{})
}

// OpenIndex builds the run's one code-search index and returns it with the
// function that closes it. When it cannot be built it returns a nil index,
// why, and a no-op closer: navigation never fails a run, and without an index
// the phases search with search_files.
func OpenIndex(ws *workspace.Workspace) (idx tools.Index, unavailable string, closeFn func()) {
	idx, err := NewIndex(ws)
	switch {
	case err != nil:
		return nil, err.Error(), func() {}
	case idx == nil:
		return nil, "the index builder returned no index", func() {}
	}
	return idx, "", func() { _ = idx.Close() }
}
