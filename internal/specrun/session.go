package specrun

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// sessionArgs is the command line of a session with the prompt: headless,
// its stream as JSON, every permission granted, and no timer that would keep
// a finished session alive.
func sessionArgs(prompt string) []string {
	return []string{"-p", prompt, "--output-format", "stream-json", "--verbose",
		"--permission-mode", "bypassPermissions", "--disallowedTools", "ScheduleWakeup,CronCreate"}
}

// session is one claude -p process.
type session struct {
	host   host          // whose PATH finds claude, and whose environment it inherits
	runID  string        // the run it is a step of, given to it as SPECRUN_RUN_ID
	dir    string        // the repository
	stall  time.Duration // how long it may write nothing
	stream io.Writer     // where every line of its stdout goes
	errs   io.Writer     // where its stderr goes
}

// outcome is how a session ended.
type outcome struct {
	stalled     bool
	interrupted bool
	final       string // the result text of its last result event
	sessionID   string // the first session_id its stream gave
	failed      bool   // its last result event says it ended in an error
	apiStatus   int    // the HTTP status of the API error it ended with; 0 when none
}

// explain is the reason a step stops, given the reason the repository checks
// found: when the session ended in an error, that error, because the check
// that failed only says where the error left the work. A step whose checks
// all passed keeps "" whatever the session ended with.
func (o outcome) explain(reason string) string {
	if reason == "" || !o.failed {
		return reason
	}
	said := o.final
	if i := strings.IndexByte(said, '\n'); i >= 0 {
		said = said[:i]
	}
	if said = strings.TrimSpace(said); len([]rune(said)) > 200 {
		said = string([]rune(said)[:200]) + "…"
	}
	why := reasonSessionError
	if o.apiStatus != 0 {
		why = fmt.Sprintf("%s (%d)", reasonAPIError, o.apiStatus)
	}
	if said == "" {
		return why
	}
	return why + ": " + said
}

// run starts the session for the package in specDir and waits for it to end.
// Every line it writes goes to the stream as it arrives; one that writes
// nothing for the stall time is ended with every process it started. Its exit
// code decides nothing: the landing checks do, and the error its last result
// event reports, if any, explains a check that failed.
func (s *session) run(ctx context.Context, prompt string) (outcome, error) {
	var o outcome
	claude, err := s.host.lookPath("claude")
	if err != nil {
		return o, fmt.Errorf("claude could not start: %w", err)
	}
	cmd := exec.CommandContext(ctx, claude, sessionArgs(prompt)...)
	cmd.Dir = s.dir
	cmd.Env = append(slices.Clone(s.host.env), "CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS="+strconv.FormatInt(s.stall.Milliseconds(), 10))
	if s.runID != "" {
		// What the session commits or writes can name the run it was part of.
		cmd.Env = append(cmd.Env, "SPECRUN_RUN_ID="+s.runID)
	}
	cmd.Stderr = io.Discard
	if s.errs != nil {
		cmd.Stderr = s.errs
	}
	cmd.WaitDelay = 5 * time.Second
	isolate(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return o, err
	}
	if err := cmd.Start(); err != nil {
		return o, fmt.Errorf("claude could not start: %w", err)
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	timer := time.NewTimer(s.stall)
	defer timer.Stop()
read:
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				break read
			}
			timer.Reset(s.stall)
			if s.stream != nil {
				_, _ = io.WriteString(s.stream, line+"\n")
			}
			var ev struct {
				Type      string `json:"type"`
				Result    string `json:"result"`
				SessionID string `json:"session_id"`
				IsError   bool   `json:"is_error"`
				APIStatus int    `json:"api_error_status"`
			}
			if json.Unmarshal([]byte(line), &ev) == nil {
				if ev.Type == "result" {
					o.final, o.failed, o.apiStatus = ev.Result, ev.IsError, ev.APIStatus
				}
				if o.sessionID == "" {
					o.sessionID = ev.SessionID
				}
			}
		case <-timer.C:
			o.stalled = true
			s.end(cmd, out, lines)
			break read
		case <-ctx.Done():
			o.interrupted = true
			s.end(cmd, out, lines)
			break read
		}
	}
	_ = cmd.Wait()
	_ = endGroup(cmd)
	return o, nil
}

// end ends the session's process group and stops reading its output: closing
// the read end lets the reader finish even when a process that left the
// group still holds the output open.
func (s *session) end(cmd *exec.Cmd, out io.Closer, lines <-chan string) {
	_ = endGroup(cmd)
	_ = out.Close()
	for range lines {
	}
}

// runSession runs the one session of a step and saves its final message as
// <step>.log. The reason is why the step ends without its own checks (no
// session, an interrupt, a stall), or "" when the session ran to its end.
func (r *run) runSession(step, prompt string) (o outcome, reason string) {
	o, err := r.session(step).run(r.ctx, prompt)
	switch {
	case err != nil:
		reason = reasonNoSession
	case o.interrupted:
		reason = reasonInterrupted
	case o.stalled:
		reason = reasonStalled
	}
	_ = os.WriteFile(filepath.Join(r.runDir, step+".log"), []byte(o.final), 0o644)
	return o, reason
}

// countedPrograms are the programs whose Bash calls a session's measure
// counts: the bookkeeping of a session, against all it did.
var countedPrograms = []string{"speca", "specr", "git", "issue"}

// sessionCounts are what a session spent, read from its stream: its tool
// calls, and its Bash calls that ran each counted program.
type sessionCounts struct {
	ToolCalls int
	Speca     int
	Specr     int
	Git       int
	Issue     int
}

// measureStream reads what the session whose stream is at path spent:
// every tool_use block, a subagent's included since its events are in the
// same stream, each counted once by its id.
func measureStream(path string) (sessionCounts, error) {
	f, err := os.Open(path)
	if err != nil {
		return sessionCounts{}, err
	}
	defer f.Close()
	var c sessionCounts
	seen := map[string]bool{}
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 {
			c.add(line, seen)
		}
		if err == io.EOF {
			return c, nil
		}
		if err != nil {
			return sessionCounts{}, err
		}
	}
}

// add counts the tool calls of one line of a stream, an assistant event's.
func (c *sessionCounts) add(line []byte, seen map[string]bool) {
	if !strings.Contains(string(line), `"tool_use"`) {
		return
	}
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "assistant" {
		return
	}
	for _, b := range e.Message.Content {
		if b.Type != "tool_use" || (b.ID != "" && seen[b.ID]) {
			continue
		}
		seen[b.ID] = true
		c.ToolCalls++
		var input struct {
			Command string `json:"command"`
		}
		if b.Name != "Bash" || json.Unmarshal(b.Input, &input) != nil {
			continue
		}
		for _, p := range programsRun(input.Command) {
			switch p {
			case "speca":
				c.Speca++
			case "specr":
				c.Specr++
			case "git":
				c.Git++
			case "issue":
				c.Issue++
			}
		}
	}
}

// programsRun are the counted programs a shell command runs as a command
// word, each once: the first word of a command, at the start or after ;, &,
// |, ( or a newline outside quotes, past any assignments, by its name or a
// path ending in /<name>.
func programsRun(command string) []string {
	var runs []string
	for _, segment := range commandSegments(command) {
		words := strings.Fields(segment)
		for len(words) > 0 && isAssignment(words[0]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		for _, p := range countedPrograms {
			if (words[0] == p || strings.HasSuffix(words[0], "/"+p)) && !slices.Contains(runs, p) {
				runs = append(runs, p)
			}
		}
	}
	return runs
}

// commandSegments splits a command where a shell may begin a new command:
// at ;, &, |, (, ) and a newline that no quote holds.
func commandSegments(command string) []string {
	var segments []string
	var cur strings.Builder
	var quote rune
	for _, ch := range command {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
			cur.WriteRune(ch)
		case ch == '\'' || ch == '"':
			quote = ch
			cur.WriteRune(ch)
		case strings.ContainsRune(";&|()\n", ch):
			segments = append(segments, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(ch)
		}
	}
	return append(segments, cur.String())
}

// isAssignment reports whether the word sets a variable for the command
// after it, NAME=value.
func isAssignment(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	if !ok || name == "" {
		return false
	}
	for i, ch := range name {
		if ch != '_' && !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') && (i == 0 || !(ch >= '0' && ch <= '9')) {
			return false
		}
	}
	return true
}
