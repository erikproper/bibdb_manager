/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - dialogue
 *
 * The jobs' side of the dialogue (ARCHITECTURE.md §15): each job has an id, and
 * the service retains, per job, its status, its open question and its results so
 * far, as an MQTT broker retains messages. An answer names the question it
 * answers, and is checked against the open one; the first valid answer counts.
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 25.11.2026
 *
 */

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TAnswer is the answer to a question: a choice (an option's key), a text, or
// both (a choice that takes a value: "edit" and the value).
type TAnswer struct {
	Question string `json:"question"`
	Choice   string `json:"choice"`
	Text     string `json:"text"`
}

// line is the answer as the line a job reads.
func (a TAnswer) line() string {
	if a.Choice != "" {
		return a.Choice
	}
	return a.Text
}

// value is the text that comes with a choice.
func (a TAnswer) value() string {
	if a.Choice != "" {
		return a.Text
	}
	return ""
}

// answerValue is the text that came with the last answer (a choice with a value):
// the job's next AskForInput takes it instead of asking.
var answerValue atomic.Pointer[string]

func setAnswerValue(text string) {
	if text == "" {
		answerValue.Store(nil)
		return
	}
	answerValue.Store(&text)
}

func takeAnswerValue() (string, bool) {
	if p := answerValue.Swap(nil); p != nil {
		return *p, true
	}
	return "", false
}

const (
	jobRunning = "running"
	jobAsking  = "asking"
	jobDone    = "done"
	jobStopped = "stopped"
	jobFailed  = "failed"

	jobsRetained       = 200  // jobs whose state is kept (agent calls are jobs too, agent_activity.go)
	jobResultsRetained = 2000 // result parts kept per job
)

var (
	errNoSuchQuestion = errors.New("That question is not open (any more)")
)

// TJob is a job of the service and what is retained of its dialogue.
type TJob struct {
	mu       sync.Mutex
	id       string
	title    string
	from     string // "web UI", "Tasks tab", "command line in <folder>", "service"
	started  time.Time
	ended    time.Time
	state    string
	stopping bool
	status   TStatus    // as the job sent it last
	question *TQuestion // the open question (asked: waiting for its answer)
	asked    bool
	askedAt  time.Time     // when the open question was asked
	quiet    bool          // its end is not announced: what came of it is (a proposal)
	waited   time.Duration // time spent waiting for answers (not counted as the job's run)
	results  []TMessage
	dropped  int // result parts beyond jobResultsRetained
	exit     int
	reply    func(TAnswer) // gives an answer to the job
	onAsk    func()        // the job asks something (a command line's job: bring it up)
	halt     func()        // stops a job that runs beside the service's own (a plugin's run)
	log      *TWebLog      // its own part of the service log (the Activity tab's report)
	said     []string      // its last messages (whole lines; not progress), for a terminal it ran for
}

const jobSaidRetained = 8

// noteMessage keeps the whole lines of a message the job wrote (a progress line, which
// "\r" rewrites, is not kept): the terminal that asked for the job gets the last ones
// when it fails (Erik, 2026-12-02: a broken bib.config showed only "ended with exit code 1").
func (j *TJob) noteMessage(m string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, line := range strings.Split(m, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.ContainsAny(line, "\r\033") {
			j.said = append(j.said, line)
		}
	}
	if len(j.said) > jobSaidRetained {
		j.said = j.said[len(j.said)-jobSaidRetained:]
	}
}

// lastSaid is the job's last messages.
func (j *TJob) lastSaid() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.said...)
}

// logJob is the job that the service log's lines belong to: the latest one. It stays
// after the job ends, so its last lines (they reach the log through a pipe, a moment
// later) still go to it; the next job takes over.
var logJob atomic.Pointer[TJob]

var (
	jobsMu        sync.Mutex
	jobs          []*TJob // the last jobsRetained, oldest first
	jobCount      int
	questionCount atomic.Int64
)

// setFrom names what started the job (its trigger in the Activity tab).
func (j *TJob) setFrom(from string) {
	j.mu.Lock()
	j.from = from
	j.mu.Unlock()
}

// commandLineIn is the trigger of a job from a command line in dir ("command line in
// ~/Overleaf/paper").
func commandLineIn(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rest, ok := strings.CutPrefix(dir, home); ok {
			dir = "~" + rest
		}
	}
	if dir == "" {
		return "command line"
	}
	return "command line in " + dir
}

// reServiceLogLine is a line of the service's own bookkeeping in its log: a timestamped
// line ("2026-11-28 23:08:21  job …", "… search index …"), what became of the loaded
// library after a job, and a job's end ("[ended with code 0]"). A task's report in the
// Activity tab leaves them out: its trigger, times and outcome are shown beside it.
var reServiceLogLine = regexp.MustCompile(`^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d  |\[ended with code -?\d+\]$|  (library kept loaded|loading the library|library kept, \d+ entr|wrote \S+: loading afresh next time|job ended through endRun|the database changed since the last job|working database moved aside))`)

// jobLogBookkeeping reports whether a line of the service log is its bookkeeping.
func jobLogBookkeeping(line string) bool { return reServiceLogLine.MatchString(line) }

// jobLogLines is a task's part of the service log without the bookkeeping, with no more
// than one blank line in a row.
func jobLogLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	inBlock := false // a block that the Statistics tab shows (Erik, 2026-11-28), up to a blank line
	for _, l := range lines {
		if t := strings.TrimSpace(l); t == "Library statistics:" || t == "Homework:" {
			inBlock = true
			continue
		}
		if inBlock {
			if strings.TrimSpace(l) == "" {
				inBlock = false
			}
			continue
		}
		if jobLogBookkeeping(l) {
			continue
		}
		if strings.TrimSpace(l) == "" && (len(out) == 0 || strings.TrimSpace(out[len(out)-1]) == "") {
			continue
		}
		out = append(out, l)
	}
	return out
}

// retainJobs drops the oldest jobs that have ended, down to jobsRetained (jobsMu held): one
// still running is kept, however many came after it (v30.460: a Zotero harvest's agent
// calls, hundreds of jobs, pushed out the harvest's own while it asked, and its answers and
// Stop went to a job no longer found: 404).
func retainJobs() {
	for i := 0; len(jobs) > jobsRetained && i < len(jobs); {
		j := jobs[i]
		j.mu.Lock()
		running := j.state == jobRunning || j.state == jobAsking
		j.mu.Unlock()
		if running {
			i++
			continue
		}
		jobs = append(jobs[:i], jobs[i+1:]...)
	}
}

// newJob registers a job.
func newJob(title, from string) *TJob {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	jobCount++
	j := &TJob{id: fmt.Sprintf("j%d", jobCount), title: title, from: from, started: time.Now(), state: jobRunning, log: &TWebLog{}}
	logJob.Store(j)
	jobs = append(jobs, j)
	retainJobs()
	return j
}

// newRecordJob registers a job that is not the service's own running one (an agent's
// call, a request to an AI): the service log's lines stay with the job that runs.
func newRecordJob(title, from string, started time.Time) *TJob {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	jobCount++
	j := &TJob{id: fmt.Sprintf("j%d", jobCount), title: title, from: from, started: started, state: jobRunning, log: &TWebLog{}}
	jobs = append(jobs, j)
	retainJobs()
	return j
}

// findJob is the retained job with that id, or nil.
func findJob(id string) *TJob {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	for _, j := range jobs {
		if j.id == id {
			return j
		}
	}
	return nil
}

// take notes a dialogue frame of the job: its status, a part of its result, a
// question, the wait for its answer.
func (j *TJob) take(f serviceFrame) {
	if j == nil {
		return
	}
	if f.T == "ask" && j.onAsk != nil {
		defer j.onAsk() // once noted
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	switch f.T {
	case "question":
		if f.Q != nil {
			q := *f.Q // the job may ask it again (Again): a copy, with an id of its own
			q.ID = fmt.Sprintf("q%d", questionCount.Add(1))
			j.endWait()
			j.question, j.asked = &q, false
		}
	case "ask":
		if j.question == nil { // a line asked for without a question message
			j.question = &TQuestion{ID: fmt.Sprintf("q%d", questionCount.Add(1)), Kind: "text", Text: "Your answer?"}
		}
		if !j.asked { // once per question, when it is first asked
			id := j.question.ID
			j.askedAt = time.Now()
			noteQuestionAsked(id)
			if jobAskNotify != nil {
				jobAskNotify(j.title, id, j.question.Text, func() bool { q := j.openQuestion(); return q != nil && q.ID == id })
			}
		}
		j.asked, j.state = true, jobAsking
	case "status":
		if f.S != nil {
			j.status = *f.S
		}
	case "result":
		if f.R != nil {
			if len(j.results) >= jobResultsRetained {
				j.dropped++
			} else {
				j.results = append(j.results, *f.R)
			}
		}
	}
}

// currentStatus is the job's status, with its state.
func (j *TJob) currentStatus() TStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.status
	st.State = j.state
	return st
}

// lastResults are the last n result parts of these kinds.
func (j *TJob) lastResults(n int, kinds ...string) []TMessage {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := []TMessage{}
	for _, r := range j.results {
		for _, k := range kinds {
			if r.Kind == k {
				out = append(out, r)
			}
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// isAsking tells whether the job waits for an answer.
func (j *TJob) isAsking() bool {
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.asked
}

// openQuestion is the question waiting for its answer, or nil.
func (j *TJob) openQuestion() *TQuestion {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.asked {
		return nil
	}
	return j.question
}

// setReply sets how an answer reaches the job (nil: no more).
func (j *TJob) setReply(reply func(TAnswer)) {
	j.mu.Lock()
	j.reply = reply
	j.mu.Unlock()
}

// takeAnswer checks a against the open question and closes it: the question
// answered and how to reply, or why the answer is refused (a question of another
// id, or none open; an answer the question does not take: it stays open).
func (j *TJob) takeAnswer(a TAnswer) (*TQuestion, func(TAnswer), error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.asked || j.question == nil || a.Question != j.question.ID || j.reply == nil {
		return nil, nil, errNoSuchQuestion
	}
	if err := checkAnswer(j.question, a); err != nil {
		return nil, nil, err
	}
	q, reply := j.question, j.reply
	if a.line() == "q" {
		j.stopping = true
	}
	j.endWait()
	j.question, j.asked, j.state = nil, false, jobRunning
	return q, reply, nil
}

// checkAnswer tells why q does not take a (nil: it does).
func checkAnswer(q *TQuestion, a TAnswer) error {
	if strings.ContainsAny(a.Text, "\r\n") {
		return errors.New("An answer is one line")
	}
	if a.Choice == "" {
		if q.Kind == "text" {
			return nil
		}
		return errors.New("Choose one of the answers")
	}
	for _, o := range q.Options {
		if o.Key == a.Choice {
			if a.Text != "" && o.Value == "" {
				return fmt.Errorf("The answer %q takes no text", a.Choice)
			}
			return nil
		}
	}
	return fmt.Errorf("%q is not one of the answers", a.Choice)
}

// withdraw takes the open question back (the job is being stopped), and tells
// whether there was one.
func (j *TJob) withdraw() bool {
	if j == nil {
		return false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stopping = true
	open := j.asked
	if open {
		j.endWait()
		j.question, j.asked, j.state = nil, false, jobRunning
	}
	return open
}

// endWait adds the open question's wait to the job's waiting time (j.mu held).
func (j *TJob) endWait() {
	if j.asked && !j.askedAt.IsZero() {
		j.waited += time.Since(j.askedAt)
	}
	j.askedAt = time.Time{}
}

// finish notes the job's end; a long one is announced (jobEndNotify), unless it was
// stopped.
func (j *TJob) finish(code int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.endWait()
	j.question, j.asked, j.reply, j.halt = nil, false, nil, nil
	j.ended, j.exit = time.Now(), code
	switch {
	case j.stopping:
		j.state = jobStopped
	case code != 0:
		j.state = jobFailed
	default:
		j.state = jobDone
	}
	if jobEndNotify != nil && j.state != jobStopped && !j.quiet {
		reason := ""
		if len(j.said) > 0 {
			reason = j.said[len(j.said)-1]
		}
		jobEndNotify(j.title, j.state == jobFailed, j.ended.Sub(j.started)-j.waited, reason)
	}
}

// snapshot is the job's retained state, as its topics (JSON).
func (j *TJob) snapshot(results bool) map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.status
	st.State = j.state
	out := map[string]any{
		"job": j.id, "title": j.title, "from": j.from, "started": j.started.Format(time.RFC3339),
		"status": st,
	}
	if j.asked {
		out["question"] = j.question
	}
	if !j.ended.IsZero() {
		out["ended"], out["exit"] = j.ended.Format(time.RFC3339), j.exit
	}
	if results {
		out["result"] = append([]TMessage{}, j.results...)
		out["dropped"] = j.dropped
	}
	return out
}

// handleJobs lists the retained jobs, the latest first (GET /api/jobs).
func (w *TWebUI) handleJobs(rw http.ResponseWriter, r *http.Request) {
	jobsMu.Lock()
	list := append([]*TJob{}, jobs...)
	jobsMu.Unlock()
	out := queuedSaveSnapshots() // waiting for the running task: the latest
	for i := len(list) - 1; i >= 0; i-- {
		out = append(out, list[i].snapshot(false))
	}
	writeJSON(rw, out)
}

// handleJob serves one job: GET /api/job/<id> (its retained state), POST
// /api/job/<id>/answer (a TAnswer), POST /api/job/<id>/stop.
func (w *TWebUI) handleJob(rw http.ResponseWriter, r *http.Request) {
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/job/"), "/")
	j := findJob(id)
	if j == nil {
		http.NotFound(rw, r)
		return
	}
	switch {
	case r.Method == http.MethodGet && action == "":
		writeJSON(rw, j.snapshot(true))
	case r.Method == http.MethodGet && action == "log":
		// The whole report, cleaned (a block left out may span two polls), when it changed
		// since the poll that got "next" (and "current", the line being written).
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		lines, next, current := j.log.since(0)
		if jobLogBookkeeping(current) {
			current = ""
		}
		if since == next && r.URL.Query().Get("current") == current {
			writeJSON(rw, map[string]any{"unchanged": true, "next": next})
			return
		}
		writeJSON(rw, map[string]any{"lines": jobLogLines(lines), "next": next, "current": current})
	case r.Method == http.MethodPost && action == "answer":
		var a TAnswer
		if json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<16)).Decode(&a) != nil {
			http.Error(rw, "not a valid answer", http.StatusBadRequest)
			return
		}
		a.Text = strings.TrimSpace(a.Text)
		q, reply, err := j.takeAnswer(a)
		if errors.Is(err, errNoSuchQuestion) {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(rw, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		actionsTab.answered(q, a)
		reply(a)
		rw.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && action == "stop":
		s := w.service
		s.mu.Lock()
		stop := s.jobStop
		if s.job != j {
			stop = nil
		}
		s.mu.Unlock()
		if stop == nil { // a plugin's run: its own stop, until it ends
			j.mu.Lock()
			stop = j.halt
			j.mu.Unlock()
		}
		if stop == nil {
			http.Error(rw, "That job is not running", http.StatusConflict)
			return
		}
		stop()
		rw.WriteHeader(http.StatusNoContent)
	default:
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
	}
}
