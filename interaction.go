/*
 *
 * Module:    bibdb_manager
 * Component:
 * - interaction
 *
 * This module is concerned with the interaction with the user.
 * For the moment, it only involves the reporting of errors and warnings.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 18.11.2026
 *
 */

package main

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// isTTY is true when a person is there (see TUserIO.IsInteractive).
// Non-interactive sessions (pipes, CI, scripts) get data-only output: all
// messages are silenced and interactive prompts fail fast so nothing blocks.
var isTTY = userIO.IsInteractive()

// readStdinLine blocks until the user types a line and returns it trimmed of
// whitespace (including any stray \r). Closed stdin (end of input, Ctrl-D) quits
// as "q" would: returning "" made the question loops ask again forever.
func readStdinLine() string {
	setAnswerValue("") // a value with the previous answer, not taken: not for a later question
	userIO.RequestInput()
	if inServiceJob {
		libraryLock.Unlock() // the web UI may read the library while the job waits
	}
	line, ok := <-userIO.Input()
	if inServiceJob {
		libraryLock.Lock()
	}
	if !ok {
		messageln()
		quitNow()
		return "q"
	}
	return strings.TrimSpace(line)
}

// TProgressTicker renders an in-place progress counter in the messages.
// A nil receiver is safe on all methods.
// Create with (r *TInteraction).NewProgressTicker.
type TProgressTicker struct {
	label       string
	total       int // 0 = indeterminate
	current     int
	totalWidth  int // digits in total; 0 when indeterminate
	rendered    bool
	interaction *TInteraction
	lastRender  time.Time
	loggedPct   int       // the last percentage written to the log (logProgress)
	started     time.Time // when the step began: only a long one is logged
	NoLog       bool      // the caller logs its progress itself (the PDF check: of all PDFs)
}

// tickerRenderInterval throttles redraws for fast, tight loops (e.g. scanning
// hundreds of thousands of entries where most iterations are a no-op continue).
// Without this, Step()/SetCount() redraw on literally every call — far faster
// than a terminal or a human eye can track, seen live as a line that "keeps
// flashing in/out completely" rather than a normal steadily-updating counter.
const tickerRenderInterval = 80 * time.Millisecond

// dueToRender reports whether enough time has passed since the last redraw to
// draw another one. Always true for the very first frame (t.rendered false)
// so progress appears immediately rather than after an initial delay.
func (t *TProgressTicker) dueToRender() bool {
	return !t.rendered || time.Since(t.lastRender) >= tickerRenderInterval
}

var activeTicker *TProgressTicker

// SpinnerInterrupt clears the current ticker line so a warning/error/progress
// message can print cleanly on its own line. The ticker is not stopped; the next
// Step/Tick call redraws it.
func SpinnerInterrupt() {
	if !isTTY {
		return
	}
	if activeTicker != nil {
		clearCounter()
		activeTicker.rendered = false
	}
}

// SpinnerCommit makes the current ticker line permanently visible by ending it
// with a newline. Use immediately before a multi-line interactive dialog so the
// user can see the progress count above the dialog.
func SpinnerCommit() {
	if !isTTY {
		return
	}
	if activeTicker != nil && activeTicker.rendered {
		if _, ok := dialogueClient(); !ok {
			message("\n")
		}
		activeTicker.rendered = false
	}
}

// NewProgressTicker creates and activates a ticker with the given label and total.
// Pass total=0 for indeterminate progress (running count without a percentage).
// Returns nil (no-op) when not on a TTY, or when interaction is silenced or progress is suppressed.
// The label is prefixed by progressPrefix (if any).
func (r *TInteraction) NewProgressTicker(label string, total int) *TProgressTicker {
	if !isTTY || r.silenced || r.progressSuppressed {
		return nil
	}
	w := 0
	if total > 0 {
		w = len(fmt.Sprintf("%d", total))
	}
	t := &TProgressTicker{
		label:       r.progressPrefix + label,
		total:       total,
		totalWidth:  w,
		interaction: r,
		loggedPct:   -1,
		started:     time.Now(),
	}
	activeTicker = t
	return t
}

// SetTotal updates the ticker's total (and the digit-width used to pad
// current/total) for subsequent renders. For a total that's really just a
// snapshot taken before the loop started — e.g. -update_all_dblp_entries,
// where checking a parent's children can create new entries mid-run — call
// this every iteration with a cheap, O(1) count (e.g. len(entryCache), not a
// full re-scan) so the percentage tracks reality instead of drifting past 100%
// and needing to be clamped.
func (t *TProgressTicker) SetTotal(total int) {
	if t == nil || total == t.total {
		return
	}
	t.total = total
	if total > 0 {
		t.totalWidth = len(fmt.Sprintf("%d", total))
	} else {
		t.totalWidth = 0
	}
}

// render redraws the progress line in place via \r\033[K (clears to EOL before
// writing, so any character the user typed on the same line is erased).
// Determined mode:   label:  N/Total (XX%)
// Indeterminate:     label: N
// Indeterminate/idle: label: ...
// logProgress writes the progress to the log every 1 % of a counted step that has run
// for 10 s or more (Erik,
// 2026-11-27: a long job showed no progress in the log; the counter itself is live,
// and no log line).
func (t *TProgressTicker) logProgress() {
	if t.NoLog || t.total < 100 || time.Since(t.started) < 10*time.Second {
		return // a short step (the load's) adds no lines
	}
	pct := t.current * 100 / t.total
	if pct == t.loggedPct || pct > 100 {
		return
	}
	t.loggedPct = pct
	if t.rendered {
		clearCounter()
		t.rendered = false
	}
	emit(TMessage{Kind: "progress", Text: fmt.Sprintf("%s: %d%% (%d of %d)", t.label, pct, t.current, t.total)})
}

func (t *TProgressTicker) render() {
	if t == nil {
		return
	}
	text := t.label + ": ..."
	if t.total > 0 {
		// total is a snapshot taken before the loop starts, not a true ceiling —
		// callers that also drain newly-created entries or count nested sub-items
		// (e.g. -update_all_dblp_entries counting DBLP children checked along the
		// way) can legitimately push current past it. The raw counts are still
		// useful there, but the percentage must never claim more than 100% done.
		pct := float64(t.current) * 100.0 / float64(t.total)
		if pct > 100 {
			pct = 100
		}
		text = fmt.Sprintf("%s:  %*d/%d (%.0f%%)", t.label, t.totalWidth, t.current, t.total, pct)
	} else if t.current > 0 {
		text = fmt.Sprintf("%s: %d", t.label, t.current)
	}
	emit(TMessage{Kind: "progress", Text: text, Live: true})
	t.rendered = true
	t.lastRender = time.Now()
}

// Step increments the count by one, redraws the line, and non-blockingly checks
// whether the user typed 'q' to request a quit.
// Returns true when a graceful quit has been requested (caller should break its loop).
func (t *TProgressTicker) Step() bool {
	if t == nil {
		return false
	}
	t.current++
	t.pollForQuit()
	t.logProgress()
	if t.dueToRender() {
		t.render()
	}
	return t.interaction != nil && t.interaction.QuitWasRequested()
}

// SetCount sets the count to n (without incrementing), polls for a 'q' quit
// request, redraws the line, and returns true when a graceful quit has been
// requested (caller should break its loop).
func (t *TProgressTicker) SetCount(n int) bool {
	if t == nil {
		return false
	}
	t.current = n
	t.pollForQuit()
	t.logProgress()
	if t.dueToRender() {
		t.render()
	}
	return t.interaction != nil && t.interaction.QuitWasRequested()
}

// Tick redraws without incrementing, polls for a 'q' quit request, and returns
// true when a graceful quit has been requested.
// Use in time-based polling loops where no per-iteration count is available.
func (t *TProgressTicker) Tick() bool {
	if t == nil {
		return false
	}
	t.pollForQuit()
	if t.dueToRender() {
		t.render()
	}
	return t.interaction != nil && t.interaction.QuitWasRequested()
}

// pollForQuit did check, without blocking, whether "q" was typed: that read the
// keyboard during every ticker, eating what was typed ahead for the shell. Since
// 30.59 input is read only when asked (TUserIO.RequestInput); Ctrl-C stops a run
// gracefully.
func (t *TProgressTicker) pollForQuit() {}

// WasAborted reports whether a graceful quit has been requested on the ticker's
// associated interaction. Use when Step()/SetCount() is called inside a
// conditional and cannot return a bool directly to the loop header.
func (t *TProgressTicker) WasAborted() bool {
	if t == nil {
		return false
	}
	return t.interaction != nil && t.interaction.QuitWasRequested()
}

// Done prints "label: done", advances to a new line, and deactivates the ticker.
func (t *TProgressTicker) Done() {
	if t == nil {
		return
	}
	if t.rendered {
		clearCounter()
	}
	emit(TMessage{Kind: "progress", Text: t.label + ": done"})
	t.rendered = false
	activeTicker = nil
}

// DoneQuiet clears the ticker's line (no "done" record left behind) and
// deactivates it. Use instead of Done() for a ticker nested inside a larger
// batch operation (e.g. one per parent within a bulk multi-parent pass) —
// leaving a permanent completed-line per item defeats the point of a ticker
// when there can be hundreds of items; whatever runs next just overwrites the
// same line, exactly like an in-progress Step() would.
func (t *TProgressTicker) DoneQuiet() {
	if t == nil {
		return
	}
	if t.rendered {
		clearCounter()
		if _, ok := dialogueClient(); ok {
			emit(TMessage{Kind: "progress", Live: true})
		}
	}
	t.rendered = false
	activeTicker = nil
}

type TInteraction struct {
	silenced           bool
	progressSuppressed bool // suppress Progress() output without silencing warnings/questions
	quitRequested      bool // set when user answers "q" to any question or ticker
	questionsAnswered  int  // total questions answered; snapshotted before/after runHarvestEntry
	deferMessages      bool
	deferredWarnings   []string
	deferredErrors     []string
	progressPrefix     string // extra indent prepended to all Progress() messages and ticker labels
}

// interrupted is set by Ctrl-C (SIGINT/SIGTERM, see main). It is one flag for every
// TInteraction: the library keeps a copy of Reporting (Initialise), so setting
// Reporting.quitRequested was not seen by the loops that ask the library or its
// tickers, and Ctrl-C did not stop e.g. the watch (2026-11-22).
var interrupted atomic.Bool

// QuitWasRequested reports whether the user asked to stop at any prompt or ticker,
// or by Ctrl-C.
func (r *TInteraction) QuitWasRequested() bool {
	return r.quitRequested || interrupted.Load()
}

// QuestionsAnswered returns the running total of user answers (WarningQuestion + ConfirmAction).
func (r *TInteraction) QuestionsAnswered() int {
	return r.questionsAnswered
}

// ResetQuestionFlag is a no-op retained for call-site compatibility; to be removed in 17.2 cleanup.
func (r *TInteraction) ResetQuestionFlag() {}

// noPersonToAnswer stops a run that reaches a question without a person to answer it
// (stdin not a terminal: a script, an agent). It prints the question and why it stops,
// and ends with exitUnanswered (Erik, 2026-11-28: such a run ended silently with exit 0,
// so 13 merges did nothing and said nothing). The work done before stays, as after a
// "q", except for a command that is all or nothing (discardOnQuit: a merge).
func (r *TInteraction) noPersonToAnswer(question, warning string) {
	r.quitRequested = true
	if warning != "" {
		messageln(strings.TrimRight(warning, "\n"))
	}
	messagef("Question: %s\n", question)
	messageln("Not answered: no person to answer it (stdin is not a terminal). Stopped; run it at a terminal or in the web UI.")
	quitNowWith(exitUnanswered)
}

// AskForInput prints prompt and returns the trimmed line the user types.
// Typing "q" quits immediately (see quitNow) and never returns.
// In non-TTY sessions, quits immediately (see quitNow) and never returns.
func (r *TInteraction) AskForInput(prompt string) (string, error) {
	if !isTTY {
		r.noPersonToAnswer(prompt, "")
		return "", nil
	}
	if v, ok := takeAnswerValue(); ok { // it came with the choice that leads here
		return v, nil
	}
	SpinnerInterrupt()
	sendQuestion(&TQuestion{Kind: "text", Text: prompt})
	line := readStdinLine()
	if line == "q" {
		r.quitRequested = true
		quitNow()
		return "", nil
	}
	return line, nil
}

// Disable any output to standard out.
func (r *TInteraction) SetInteractionOff() {
	r.silenced = true
}

// Enable any output to standard out.
func (r *TInteraction) SetInteractionOn() {
	r.silenced = false
}

// Status of interaction.
func (r *TInteraction) InteractionIsOff() bool {
	return r.silenced
}

// Set the interaction status to the specified state
func (r *TInteraction) SetInteraction(status bool) {
	r.silenced = status
}

// printWarningLine prints a WARNING line immediately, bypassing any deferral.
// Clears any active ticker first and inserts a blank line before the message.
func (r *TInteraction) printWarningLine(warning string, context ...any) {
	if !warningsShown() {
		return
	}
	SpinnerInterrupt()
	emit(TMessage{Kind: "warning", Text: sprintfIfArgs(warning, context...)})
}

// printWarningLineGrouped is printWarningLine without the leading blank line — for a
// warning that directly follows its own related Progress line and should stay visually
// grouped with it (e.g. "Downloading PDF for X: url" / "WARNING: Download failed..."),
// rather than having the leading blank line wedge itself between the two.
func (r *TInteraction) printWarningLineGrouped(warning string, context ...any) {
	if !warningsShown() {
		return
	}
	SpinnerInterrupt()
	emit(TMessage{Kind: "warning", Text: sprintfIfArgs(warning, context...), Tight: true})
}

// printErrorLine prints an ERROR line immediately, bypassing any deferral.
func (r *TInteraction) printErrorLine(errorMessage string, context ...any) {
	if !warningsShown() {
		return
	}
	SpinnerInterrupt()
	emit(TMessage{Kind: "error", Text: sprintfIfArgs(errorMessage, context...)})
}

// BeginDeferringMessages enables warning/error deferral and clears any buffered messages.
func (r *TInteraction) BeginDeferringMessages() {
	if !isTTY {
		return
	}
	r.deferMessages = true
	r.deferredWarnings = nil
	r.deferredErrors = nil
}

// FlushDeferredMessages stops deferral and prints buffered warnings and errors
// as indented blocks under "Warnings:" and "Errors:" section headers.
// Empty sections are omitted.
func (r *TInteraction) FlushDeferredMessages() {
	r.deferMessages = false
	if !isTTY {
		r.deferredWarnings = nil
		r.deferredErrors = nil
		return
	}
	if len(r.deferredWarnings) > 0 {
		emit(TMessage{Kind: "list", Text: "Warnings", Items: r.deferredWarnings})
	}
	if len(r.deferredErrors) > 0 {
		emit(TMessage{Kind: "list", Text: "Errors", Items: r.deferredErrors})
	}
	if len(r.deferredWarnings) > 0 || len(r.deferredErrors) > 0 {
		emit(TMessage{Kind: "note"})
	}
	r.deferredWarnings = nil
	r.deferredErrors = nil
}

// Reporting errors.
// The error message should provide the formatting.
func (r *TInteraction) Error(errorMessage string, context ...any) bool {
	if warningsShown() && !r.silenced {
		if r.deferMessages {
			r.deferredErrors = append(r.deferredErrors, fmt.Sprintf(errorMessage, context...))
		} else {
			r.printErrorLine(errorMessage, context...)
		}
	}

	return true
}

// Reporting warnings.
// The warning message should provide the formatting.
func (r *TInteraction) Warning(warning string, context ...any) bool {
	if warningsShown() && !r.silenced {
		if r.deferMessages {
			r.deferredWarnings = append(r.deferredWarnings, fmt.Sprintf(warning, context...))
		} else {
			r.printWarningLine(warning, context...)
		}
	}

	return true
}

// WarningGrouped behaves like Warning but omits the leading blank line, so the
// warning stays visually grouped with a Progress line immediately preceding it
// instead of having a blank line wedge itself in between. Callers are responsible
// for printing their own trailing separator (e.g. stderrPrintf("\n")) once the
// group (progress line + warning) is complete.
func (r *TInteraction) WarningGrouped(warning string, context ...any) bool {
	if warningsShown() && !r.silenced {
		if r.deferMessages {
			r.deferredWarnings = append(r.deferredWarnings, fmt.Sprintf(warning, context...))
		} else {
			r.printWarningLineGrouped(warning, context...)
		}
	}

	return true
}

// WarningQuestion presents a question and waits for one of the listed options.
// "q" is always accepted (in addition to the named options) and quits
// immediately (see quitNow) — it never returns to the caller.
// When warning is non-empty it is printed immediately (bypassing any deferral)
// as inline context for the question.
// In non-TTY sessions, quits immediately (see quitNow) and never returns.
func (r *TInteraction) WarningQuestion(question string, options TStringSet, warning string, context ...any) string {
	return r.warningQuestionCore(nil, question, options, warning, false, context...)
}

// WarningQuestionAbout is WarningQuestion with what the caller knows about the
// question (its topic, entries, values) for a client that shows it as a message.
func (r *TInteraction) WarningQuestionAbout(about TQuestion, question string, options TStringSet, warning string, context ...any) string {
	return r.warningQuestionCore(&about, question, options, warning, false, context...)
}

// WarningQuestionGrouped behaves like WarningQuestion but omits the leading blank
// line before the warning, so it stays visually grouped with whatever Progress
// output the caller printed immediately before it (e.g. an "Entry: ... / Current:
// ... / Superseded: ..." block) instead of having a blank line wedge itself in
// between.
func (r *TInteraction) WarningQuestionGrouped(question string, options TStringSet, warning string, context ...any) string {
	return r.warningQuestionCore(nil, question, options, warning, true, context...)
}

func (r *TInteraction) warningQuestionCore(about *TQuestion, question string, options TStringSet, warning string, grouped bool, context ...any) string {
	if !isTTY {
		r.noPersonToAnswer(question, sprintfIfArgs(warning, context...))
		return "q"
	}
	r.questionsAnswered++

	keys := options.ElementsSorted()
	if !options.Contains("q") {
		keys = append(keys, "q")
	}
	q := newChoiceQuestion(about, question, keys, sprintfIfArgs(warning, context...))
	q.Tight = grouped && warning != ""
	SpinnerInterrupt()
	for {
		sendQuestion(q)
		option := readStdinLine()
		if option == "q" {
			r.quitRequested = true
			quitNow()
			return "q"
		}
		if options.Contains(option) {
			return option
		}
		q.Again = true
	}
}

// WarningQuestionOrdered is like WarningQuestion but uses the caller-supplied slice
// to control the display order of options (useful when ASCII sort would mis-group them).
// In non-TTY sessions, quits immediately (see quitNow) and never returns.
func (r *TInteraction) WarningQuestionOrdered(question string, ordered []string, warning string, context ...any) string {
	return r.WarningQuestionOrderedAbout(TQuestion{}, question, ordered, warning, context...)
}

// WarningQuestionOrderedAbout is WarningQuestionOrdered with what the caller knows
// about the question (see WarningQuestionAbout).
func (r *TInteraction) WarningQuestionOrderedAbout(about TQuestion, question string, ordered []string, warning string, context ...any) string {
	if !isTTY {
		r.noPersonToAnswer(question, sprintfIfArgs(warning, context...))
		return "q"
	}
	valid := TStringSetNew()
	keys := append([]string{}, ordered...)
	for _, opt := range ordered {
		valid.Add(opt)
	}
	if !valid.Contains("q") {
		keys = append(keys, "q")
	}
	q := newChoiceQuestion(&about, question, keys, sprintfIfArgs(warning, context...))
	r.questionsAnswered++
	SpinnerInterrupt()
	for {
		sendQuestion(q)
		option := readStdinLine()
		if option == "q" {
			r.quitRequested = true
			quitNow()
			return "q"
		}
		if valid.Contains(option) {
			return option
		}
		q.Again = true
	}
}

// WarningYesNoQuestion presents a yes/no question; returns true for "y".
// "q" is also accepted and triggers a graceful quit (returns false).
func (r *TInteraction) WarningYesNoQuestion(question, warning string, context ...any) bool {
	options := TStringSetNew()
	options.Add("y", "n")

	answer := r.WarningQuestion(question, options, warning, context...)

	return answer == "y"
}

// WarningYesNoQuestionAbout is WarningYesNoQuestion with what the caller knows
// about the question (see WarningQuestionAbout).
func (r *TInteraction) WarningYesNoQuestionAbout(about TQuestion, question, warning string, context ...any) bool {
	options := TStringSetNew()
	options.Add("y", "n")
	return r.WarningQuestionAbout(about, question, options, warning, context...) == "y"
}

// statRow is a label/value/comment triple for printStatBlock.
// comment is optional; when non-empty it is printed after the value.
type statRow struct {
	label   string
	value   string
	comment string
}

// statTable is rows under header as a table message.
func statTable(header string, rows []statRow) TMessage {
	m := TMessage{Kind: "table", Text: strings.TrimSuffix(header, ":")}
	for _, r := range rows {
		m.Rows = append(m.Rows, TMessageRow{Label: r.label, Value: r.value, Note: r.comment})
	}
	return m
}

// logStatBlock writes rows of label, value and comment under header to the log.
func logStatBlock(header string, rows []statRow, trailingBlank bool) {
	if !isTTY {
		return
	}
	message(renderMessage(statTable(header, rows)))
	if trailingBlank {
		messageln()
	}
}

// printStatBlock shows rows of label, value and comment under header: a table of
// the function's result (and in the log).
func printStatBlock(header string, rows []statRow, trailingBlank bool) {
	if !isTTY {
		return
	}
	emit(statTable(header, rows))
	if trailingBlank {
		emit(TMessage{Kind: "note"})
	}
}

// ConfirmAction always prompts the user for y/n/q confirmation, even when the
// interaction is silenced. Use for safety gates that must not be skipped
// by batch-mode callers. "q" quits immediately (see quitNow) and never returns.
// In non-TTY sessions, quits immediately (see quitNow) and never returns.
func (r *TInteraction) ConfirmAction(prompt string) bool {
	return r.ConfirmActionAbout(TQuestion{}, prompt)
}

// ConfirmActionAbout is ConfirmAction with what the caller knows about the question
// (see WarningQuestionAbout).
func (r *TInteraction) ConfirmActionAbout(about TQuestion, prompt string) bool {
	if !isTTY {
		r.noPersonToAnswer(prompt, about.Warning)
		return false
	}
	r.questionsAnswered++
	SpinnerInterrupt()
	q := newChoiceQuestion(&about, prompt, []string{"y", "n", "q"}, "")
	q.Confirm = true
	for {
		sendQuestion(q)
		answer := readStdinLine()
		if answer == "y" || answer == "n" {
			return answer == "y"
		}
		if answer == "q" {
			r.quitRequested = true
			quitNow()
			return false
		}
		q.Again = true
	}
}

// progressInLog: the running job is one of the service's or the web UI's, whose output
// is its report in the Activity tab: its progress goes there too, as it would to a
// terminal (Erik, 2026-11-29: a report that says what the job did). A command line's
// job without a terminal (a script) leaves it out, as before.
var progressInLog bool

// warningsInLog: the running job has no person at a terminal, and its output goes to the
// service log only (the Select tab's Sync, an agent's). Its warnings and errors are then
// shown there (v30.382; before, a sync dropped them: a key that the library lacks was
// skipped without a word). Not for a job that also answers the page with its output.
var warningsInLog bool

// warningsShown tells whether warnings and errors are shown.
func warningsShown() bool { return isTTY || warningsInLog }

// Reporting progres.
// The progress message should provide the formatting.
func (r *TInteraction) Progress(progress string, context ...any) bool {
	if (isTTY || progressInLog) && !r.silenced && !r.progressSuppressed {
		SpinnerInterrupt()
		emit(TMessage{Kind: "progress", Indent: r.progressPrefix, Text: sprintfIfArgs(progress, context...)})
	}
	return true
}

// sprintfIfArgs formats format with args, or returns it as it is without args (a
// warning without arguments may hold a literal "%").
func sprintfIfArgs(format string, args ...any) string {
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}
