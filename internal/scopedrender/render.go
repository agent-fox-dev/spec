// Package scopedrender renders a version 3 package scoped to one task, the
// Markdown specr <package> --task N writes, so that speca's --begin and specr
// write the same bytes.
package scopedrender

import (
	"fmt"
	"slices"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
)

// Sections is the closed set of parts a render is made of, in the order the
// format renders them (§11.1).
var Sections = envelope.Sections()

// heading is each section's top-level heading, the one afspec.RenderCombined
// gives it, so every form of the render reads alike.
var heading = map[string]string{
	"prd":          "PRD",
	"architecture": "Architecture",
	"requirements": "Requirements",
	"tasks":        "Tasks",
}

// Render is a render of a package by its sections.
type Render struct {
	// Markdown is the render.
	Markdown string
	// Sections are the sections it holds, in the format's order.
	Sections []string
	// Reduced is what a budget dropped: envelope.ReducedArchitecture and
	// envelope.ReducedCheckDetail, in that order; nil when nothing was.
	Reduced []string
	// ArchitectureAbsent is true when only asked for the architecture and the
	// package has no architecture.md.
	ArchitectureAbsent bool
}

// Task renders spec scoped to the task with the given id, which the plan has:
// a line naming the package and the task, then each section of only (every
// section when only is nil) under its heading, the inbound handoffs read from
// the packages of specsDir. budget, when given, is the render's token budget.
func Task(spec *afspec.Spec, id int, specsDir string, only []string, budget ...afspec.RenderOption) Render {
	inbound := afspec.WithInboundHandoffs(afspec.InboundHandoffs(specsDir, spec))
	parts := spec.RenderIndividualScoped(id, append(slices.Clone(budget), inbound)...)
	full := spec.RenderIndividualScoped(id, inbound)
	title := ""
	if t, ok := spec.GetTask(id); ok {
		title = t.Title
	}
	header := fmt.Sprintf("> The package %s, scoped to task %d: %s. What the task owns is rendered in full; "+
		"requirements and tasks it does not own are listed by id and title only.\n\n",
		Code(spec.SpecID+"_"+spec.SpecName), id, title)
	r := Assemble(header, parts, only)
	r.Reduced = reduced(spec, parts, full)
	return r
}

// Assemble writes header, then each section of parts that only names (every
// one when only is nil) under its heading, in the format's order.
func Assemble(header string, parts map[string]string, only []string) Render {
	var b strings.Builder
	b.WriteString(header)
	r := Render{Sections: []string{}}
	for _, key := range Sections {
		if only != nil && !slices.Contains(only, key) {
			continue
		}
		body, ok := parts[key]
		if !ok {
			if key == "architecture" && only != nil {
				r.ArchitectureAbsent = true
			}
			continue
		}
		fmt.Fprintf(&b, "# %s\n\n%s\n", heading[key], body)
		r.Sections = append(r.Sections, key)
	}
	r.Markdown = b.String()
	return r
}

// reduced says what a budgeted render by sections dropped, against the same
// render without a budget.
func reduced(spec *afspec.Spec, got, full map[string]string) []string {
	var out []string
	if _, ok := got["architecture"]; spec.Architecture != "" && !ok {
		out = append(out, envelope.ReducedArchitecture)
	}
	if got["requirements"] != full["requirements"] {
		out = append(out, envelope.ReducedCheckDetail)
	}
	return out
}

// Code renders s as a Markdown code span.
func Code(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	return fence + s + fence
}
