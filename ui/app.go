package ui

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/messagescroller"

	"alma-herdr/catalog"
	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// ViewMode switches the main pane between the beautified chat stream and the
// raw VT100 terminal fallback view.
type ViewMode uint8

const (
	ViewChat ViewMode = iota
	ViewTerminal
)

// Options configures an App.
type Options struct {
	Backend core.Backend // defaults to NewDemoStore() when nil
	Mode    theme.Mode   // defaults to theme.ModeLight
	Width   int          // defaults to 1240
	Height  int          // defaults to 780
	Title   string       // defaults to "alma-herdr"
	// Host is the editor the views are part of. Without one, Config is a window of
	// the app's own that has the parts of an editor the views need.
	Host Host
	// Window is the part of the page that a picture opened large covers; nil for
	// all of it.
	Window Area
	// HeaderRoom is what the editor keeps for a button of its own at the end of the
	// chat's header while the chat is beside the editor.
	HeaderRoom float32
	// Notice, when there is one, stands in for the views; asked with every paint.
	Notice func() *Notice
	// Workspace is the folder whose conversations are listed first.
	Workspace string
	// DataDir keeps drafts, pins and such across restarts; "" forgets them.
	DataDir string
	// PromptGuard is how long a dialog is up before keys answer it: what was typed
	// for the message box as it came up is no answer. Defaults to 1.5 s; negative
	// for none.
	PromptGuard time.Duration
	// Translate generates one text with the AI provider Lithe configures. Nil
	// when there is none, which leaves AI translation off.
	Translate func(ctx context.Context, system, prompt string) (string, error)
	// Failed records background work that failed; nil discards it.
	Failed func(operation string, err error)
}

// promptUIState is what the user did with the dialog on screen.
type promptUIState struct {
	promptSig       string // the dialog it is about
	shownAt         time.Time
	kbIndex         int  // the row the keyboard is on
	moved           bool // by the arrow keys
	checks          map[int]bool
	editingIndex    int // the row being written in; -1 for none
	freeText        string
	commandExpanded bool
	chosen          int  // the answer given; -1 for none
	answering       bool // the CLI is being given one
}

// paneState holds per-session view state (scroll position, expanded groups/tools,
// markdown layout caches, draft text, and terminal handlers).
type paneState struct {
	scroller        messagescroller.State
	scrollToEnd     bool    // keep the newest message in view; off once the reader scrolls away
	followed        bool    // the same when the chat was last drawn
	settleFrames    int     // paints left until the layout of new content is known
	revealY         float32 // offset that puts a just unfolded row at the top; 0 for none
	anchorHeight    float32 // content height before older messages were put above it
	chatLimit       int
	loadingOlder    bool            // an older page is being read from disk
	folds           map[string]bool // what the user unfolded, or folded
	markdown        map[string]*markdownSelection
	markdownText    map[string]markdownCache // HTML converted to Markdown, by key
	sentText        map[string]sentMarkdown  // messages of the user's with links, by key
	markdownGen     map[string]uint64        // image generation each Markdown view was laid out at
	monos           map[string]*monoText
	diffs           map[string]*diffView
	blocks          []chatBlock
	imageSources    []string       // for checking image changes without hashing entire data URLs
	shown           []shownPicture // the pictures of the last paint, in order
	blocksOf        uint64         // the items they are made of
	usageCard       usageCard
	replyMenu       string
	menuOpen        bool
	reactionMenu    string
	reactionOpen    bool
	translations    map[string]string
	hoverTurn       int    // the turn the pointer is on
	copied          string // the message that was just copied
	copiedAt        time.Time
	queuedAt        time.Time // when the CLI was asked to take queuedIDs now
	queuedIDs       string
	prompt          promptUIState
	dismissedLimit  string // the usage limit whose card was put away
	rail            railState
	draft           string
	attachedFiles   []string
	focus           bool // the message box has to take the keyboard
	editor          *text.Editor
	rows            components.TextareaLayout
	cardWidth       float32 // of the composer, as last painted
	cardHeight      float32
	comp            completionState
	nav             historyNav
	sent            []string  // messages of a conversation without an ID yet
	failure         string    // why the draft was not sent
	failedOn        string    // the dialog that is in its way
	stopAt          time.Time // when the running turn was asked to stop
	term            termView
	sessionID       string
	mode            ViewMode
	permMenuOpen    bool
	picker          modelPicker
	lastMessageSeen string
}

func newPaneState(sessionID string) *paneState {
	ps := &paneState{
		chatLimit:    recentItems,
		scrollToEnd:  true,
		folds:        make(map[string]bool),
		markdown:     make(map[string]*markdownSelection),
		markdownText: make(map[string]markdownCache),
		sentText:     make(map[string]sentMarkdown),
		markdownGen:  make(map[string]uint64),
		monos:        make(map[string]*monoText),
		diffs:        make(map[string]*diffView),
		prompt:       promptUIState{editingIndex: -1, chosen: -1, checks: make(map[int]bool)},
		sessionID:    sessionID,
	}
	ps.scroller.OnScroll = func(offset float32) {
		// The end that was asked for is reported as well, once it is known where
		// that is; no one scrolled then.
		if ps.followed && offset >= ps.scroller.ContentHeight()-ps.scroller.ViewportHeight()-1 {
			ps.scroller.Offset = min(ps.scroller.Offset, offset)
			return
		}
		ps.rail.letGo()
		ps.scroller.Offset = offset
		ps.scrollToEnd = offset >= ps.scroller.ContentHeight()-ps.scroller.ViewportHeight()-4
	}
	return ps
}

// App is what the views share: which conversation is open, and for each one its
// draft, scroll position and unfolded rows. The history and the chat may be in
// one window or in two; both run on the same thread.
type App struct {
	backend core.Backend
	opts    Options
	host    Host
	shell   *shell // the host of the app's own window; nil in an editor

	mode      theme.Mode
	palette   theme.Palette
	vivaTheme gfx.Theme

	place     Place    // where the one chat is, or was last
	panel     gfx.Rect // host bounds while drawing an embedded view
	chatWidth float32  // of the chat as it is painted
	chatAway  bool     // the window with the chat is out of sight

	selectedWorkspace string // "" means All
	activeSessionID   string
	split             chatSplit
	drag              sessionDrag
	rows              map[gfx.ID]string

	speech *speechPlayback
	prefs  *prefs

	// translation holds the AI translation of the thinking and replies shown.
	translation translationStore

	// The list of conversations.
	held               heldSection
	past               pastPage
	workspaces         workspacePicker
	unreadOnly         bool
	hoveredRow         string
	cutRow             string // the row under the pointer, when its title does not fit
	tip, tipNext       titleTip
	rowPermID          string // the row whose permission panel is open, or was last
	rowPermOpen        bool
	rowPermAbove       bool
	listMenuOpen       bool
	undone             undoneNotice
	quota              quotaGlance
	confirmDeleteID    string
	confirmArchiveDone bool // asked whether to archive all that is done
	launchErr          *launchFailure
	handoff            *handoff

	// Popover/menu open flags
	launcherOpen  bool
	themeMenuOpen bool

	catalog         agentCatalog
	files           fileIndex
	switching       map[string]bool // conversations whose model is being changed, or that go on now
	pictures        map[string]*picture
	pictureReads    int  // outstanding reads for this window
	markdownWaiting bool // a layout missed an image while all readers were busy

	// Lightweight transient status feedback
	toastText  string
	toastAt    time.Time
	toastError bool

	viewer *viewer // the picture over the window; nil for none

	panes       map[string]*paneState
	markdownGen uint64 // bumped when a Markdown image finishes reading
	composers   map[gfx.ID]string
	chatPage    *ui.Page // of the window the chat is in

	mu    sync.Mutex
	wakes []*redraw // one for each window the views are in
	queue []func()  // for the painting thread, see later
	unsub func()
}

// New constructs an App wired to opts.Backend (or NewDemoStore() if nil).
func New(opts Options) *App {
	if opts.PromptGuard == 0 {
		opts.PromptGuard = 1500 * time.Millisecond
	}
	if opts.Backend == nil {
		opts.Backend = NewDemoStore()
	}
	if opts.Mode == "" {
		opts.Mode = theme.ModeLight
	}
	if opts.Width <= 0 {
		opts.Width = 1240
	}
	if opts.Height <= 0 {
		opts.Height = 780
	}
	if opts.Title == "" {
		opts.Title = "alma-herdr"
	}

	prefs := openPrefs(opts.DataDir)
	a := &App{
		backend:   opts.Backend,
		opts:      opts,
		mode:      opts.Mode,
		place:     prefs.place(),
		panes:     make(map[string]*paneState),
		rows:      make(map[gfx.ID]string),
		composers: make(map[gfx.ID]string),
		host:      opts.Host,
		prefs:     prefs,

		switching: make(map[string]bool),
		pictures:  make(map[string]*picture),
	}
	if src, ok := opts.Backend.(interface{ Catalog() agentCatalog }); ok {
		a.catalog = src.Catalog()
	} else {
		a.catalog = &catalog.Catalog{DataDir: opts.DataDir, Changed: a.wake}
	}
	if a.host == nil {
		a.shell = &shell{app: a, historyOpen: true, chatOpen: true}
		a.host = a.shell
	}
	if r, ok := opts.Backend.(resumer); ok && a.prefs.manualResume() {
		r.SetAutoResume(false)
	}
	a.applySleep()
	a.selectWorkspaceFolder(opts.Workspace)
	a.SetPalette(theme.ForMode(opts.Mode))

	a.activeSession()
	a.unsub = a.backend.Subscribe(func(core.SnapshotEvent) { a.wake() })
	return a
}

// wake asks for another paint of every window. Any goroutine may call it.
func (a *App) wake() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.wakes {
		w.ask()
	}
}

// redraw asks one window for a paint that builds its view again. It hands the
// window an update that does nothing, since the pinned Viva loses a bare
// Invalidate that arrives with the next step of an animation: that step only draws
// the spinner again. A Viva that keeps it makes this unnecessary.
type redraw struct {
	window app.Delivery
	latest *app.Latest
}

func newRedraw() *redraw {
	r := &redraw{}
	r.latest = r.window.NewLatest()
	return r
}

func (r *redraw) ask() { r.window.PostLatest(r.latest, func() {}) }

// Close detaches backend subscriptions and writes down what is to be remembered.
func (a *App) Close() {
	a.stopSpeech()
	_ = a.prefs.save()
	if a.unsub != nil {
		a.unsub()
		a.unsub = nil
	}
}

// Backend returns the underlying core.Backend.
func (a *App) Backend() core.Backend { return a.backend }

// Mode returns the current theme mode (Light / Dark / SoftDark).
func (a *App) Mode() theme.Mode { return a.mode }

// SetMode switches the active theme palette and updates the bound Viva theme.
func (a *App) SetMode(mode theme.Mode) {
	a.mode = mode
	a.SetPalette(theme.ForMode(mode))
}

// SetPalette dresses the views in p, such as the theme of the editor around them.
func (a *App) SetPalette(p theme.Palette) {
	a.palette = p
	a.vivaTheme = p.Theme()
	a.backend.SetTerminalColors(p.Terminal.Colors())
	a.wake()
}

// Palette returns the active Herdr/Magpie design palette.
func (a *App) Palette() theme.Palette { return a.palette }

// ActiveSessionID returns the currently selected session ID.
func (a *App) ActiveSessionID() string { return a.activeSessionID }

// SelectSession activates the given session ID.
func (a *App) SelectSession(id string) {
	if id == "" {
		return
	}
	if a.activeSessionID != id {
		a.stopSpeech()
	}
	if a.split.open() && !a.split.has(id) {
		if sess, ok := a.backend.Session(id); ok && sess.Archived {
			a.split = chatSplit{bounds: a.split.bounds}
		} else {
			a.split.replace(a.activeSessionID, id)
		}
	}
	if old := a.panes[a.activeSessionID]; old != nil {
		old.permMenuOpen = false
		old.picker = modelPicker{}
	}
	a.activeSessionID = id
	a.closeViewer()
	a.wake()
}

// ViewMode returns whether Chat or Terminal view is active.
func (a *App) ViewMode() ViewMode {
	if sess, ok := a.backend.Session(a.activeSessionID); ok && sess.Agent == core.AgentShell {
		return ViewTerminal
	}
	return a.pane(a.activeSessionID).mode
}

// SetViewMode switches between ViewChat and ViewTerminal.
func (a *App) SetViewMode(mode ViewMode) {
	a.pane(a.activeSessionID).mode = mode
}

// SelectedWorkspace returns the active workspace filter ID ("" = All).
func (a *App) SelectedWorkspace() string { return a.selectedWorkspace }

// SetSelectedWorkspace filters sidebar sessions to workspaceID ("" = All).
func (a *App) SetSelectedWorkspace(workspaceID string) {
	a.selectedWorkspace = workspaceID
}

// ExpandStepGroup unfolds or folds the run of steps that begins with an item.
func (a *App) ExpandStepGroup(sessionID, firstItemID string, open bool) {
	a.pane(sessionID).folds["steps:"+firstItemID] = open
}

// ExpandToolCall unfolds or folds the detail of a tool call.
func (a *App) ExpandToolCall(sessionID, toolID string, open bool) {
	a.pane(sessionID).folds["tool:"+toolID] = open
}

// hasDraft reports whether something was typed for s and not sent.
func (a *App) hasDraft(s core.Session) bool {
	if ps := a.panes[s.ID]; ps != nil {
		return strings.TrimSpace(ps.draft) != ""
	}
	return a.prefs.draft(prefsKey(s)) != ""
}

func (a *App) pane(sessionID string) *paneState {
	ps := a.panes[sessionID]
	if ps == nil {
		ps = newPaneState(sessionID)
		if s, ok := a.backend.Session(sessionID); ok {
			ps.draft = a.prefs.draft(prefsKey(s))
		}
		a.panes[sessionID] = ps
	}
	return ps
}

// toastFor is how long a notice stays over the composer.
const toastFor = 7 * time.Second

func (a *App) showNotice(msg string) {
	a.toastText, a.toastAt, a.toastError = msg, time.Now(), false
	time.AfterFunc(toastFor+50*time.Millisecond, a.wake)
}

func (a *App) showError(msg string) {
	a.showNotice(msg)
	a.toastError = true
}

// report shows err, if there is one, and tells whether there was none.
func (a *App) report(err error) bool {
	if err == nil {
		return true
	}
	msg := err.Error()
	first, n := utf8.DecodeRuneInString(msg)
	a.showError(strings.ToUpper(string(first)) + msg[n:])
	return false
}

// renderNotice draws the notice as a pill in the middle of the bottom of its
// parent.
func (a *App) renderNotice(p theme.Palette, above float32) {
	if a.toastText == "" || time.Since(a.toastAt) >= toastFor {
		return
	}
	ink := p.Foreground
	if a.toastError {
		ink = p.Destructive
	}
	ui.Key("notice")
	ui.Row().Absolute().Left(12).Right(12).Bottom(8 + above).Justify(ui.Center).Children(func() {
		ui.Row().MaxWidth(520).MinWidth(0).PadSides(6.5, 13, 6.5, 13).Radius(theme.RadiusCard).Background(p.Popover).Border(1, p.Border).Shadow(gfx.ShadowMD).Children(func() {
			ui.Wrap(a.toastText).FontSize(12).LineHeight(16.8).MaxLines(4).Color(ink)
		})
	})
}

func (a *App) activeSession() (core.Session, bool) {
	if a.activeSessionID != "" {
		if s, ok := a.backend.Session(a.activeSessionID); ok {
			return s, true
		}
	}
	sess, ok := a.firstSession()
	a.activeSessionID = sess.ID
	return sess, ok
}

// firstSession is the conversation to show before the user picks one: the one that
// was open last in this workspace, else one that waits for the user.
func (a *App) firstSession() (core.Session, bool) {
	sessions := a.listedSessions()
	if len(sessions) == 0 {
		return core.Session{}, false
	}
	if last := a.prefs.lastOpen(a.opts.Workspace); last != "" {
		if i := slices.IndexFunc(sessions, func(s core.Session) bool { return prefsKey(s) == last }); i >= 0 {
			return sessions[i], true
		}
	}
	return sessions[max(0, slices.IndexFunc(sessions, core.Session.NeedsAttention))], true
}

func (a *App) workspaceLabel(wsID string) string {
	for _, ws := range a.backend.Workspaces() {
		if ws.ID == wsID {
			return ws.Title()
		}
	}
	return ""
}

// handleGlobalScroll routes wheel events inside the chat stream to messagescroller.State.
func (a *App) handleGlobalScroll(ev gfx.ScrollEvent) gfx.EventResult {
	if a.handoff != nil {
		return gfx.EventResult{}
	}
	if a.viewer != nil {
		a.viewer.scroll(ev)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	id := a.activeSessionID
	if a.split.open() {
		id = a.split.at(ev.X, ev.Y)
	}
	if id == "" {
		return gfx.EventResult{}
	}
	sess, ok := a.backend.Session(id)
	if !ok || sess.Agent == core.AgentShell || a.pane(id).mode != ViewChat {
		return gfx.EventResult{}
	}
	ps := a.pane(id)
	if ps.rail.wheel(ev) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if ps.scroller.Contains(ev.X, ev.Y) {
		return ps.scroller.Wheel(ev)
	}
	return gfx.EventResult{}
}

func (a *App) renderEmptyMain(p theme.Palette) {
	ui.Column().Fill().Center().Gap(10).Pad(32).Children(func() {
		ui.Text(i18n.T("herdr.sidebar.nothingHere", "No conversations here yet")).
			FontSize(theme.FontProse).
			Weight(gfx.WeightMedium).
			Color(p.Foreground)
		ui.Text(i18n.T("lithe.empty.hint", "Start one with Claude, Codex, Antigravity, pi, omp or OpenCode from the list.")).
			FontSize(theme.FontBody).
			Color(p.MutedForeground)
		a.renderNotice(p, 0)
	})
}

type historyStore interface {
	ArchivedSessions() []core.Session
	SetArchived(id string, archive bool) error
	DeleteSession(id string) error
}

type launchFailure struct {
	agent  core.AgentKind
	title  string
	detail string
}

func formatLaunchFailure(agent core.AgentKind, err error) *launchFailure {
	raw := strings.TrimSpace(err.Error())
	lower := strings.ToLower(raw)
	if agent == core.AgentShell {
		return &launchFailure{agent: agent, title: i18n.T("lithe.launch.failed", "Could not start {{name}}", "name", i18n.T("herdr.pane.screen", "Terminal")), detail: raw}
	}
	if errors.Is(err, os.ErrNotExist) ||
		strings.Contains(lower, "no such file or directory") ||
		strings.Contains(lower, "executable file not found") ||
		strings.Contains(lower, "enoent") ||
		strings.Contains(lower, "not found") {
		return &launchFailure{
			agent:  agent,
			title:  i18n.T("lithe.launch.missing", "{{name}} CLI not found", "name", agent.DisplayName()),
			detail: i18n.T("lithe.launch.missingDetail", "The command {{command}} is not installed or not in PATH. Install it and try again, or pick another CLI.", "command", agent.Command()),
		}
	}
	return &launchFailure{
		agent:  agent,
		title:  i18n.T("lithe.launch.failed", "Could not start {{name}}", "name", agent.DisplayName()),
		detail: raw,
	}
}

func (a *App) archivedSessions() []core.Session {
	store, ok := a.backend.(historyStore)
	if !ok {
		return nil
	}
	all := store.ArchivedSessions()
	out := make([]core.Session, 0, len(all)) // the caller's to sort
	for _, s := range all {
		if a.selectedWorkspace == "" || s.WorkspaceID == a.selectedWorkspace {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) archiveSession(id string, archive bool) {
	store, ok := a.backend.(historyStore)
	if !ok {
		return
	}
	if err := store.SetArchived(id, archive); err != nil {
		a.report(err)
		return
	}
	if a.confirmDeleteID == id {
		a.confirmDeleteID = ""
	}
	if s, ok := a.backend.Session(id); ok && archive {
		a.prefs.putOff(prefsKey(s), time.Time{})
		a.prefs.setDone(prefsKey(s), time.Time{})
	}
	if archive && a.split.has(id) {
		a.closePane(id)
	} else if archive && a.activeSessionID == id {
		a.activeSessionID = ""
		if sessions := a.listedSessions(); len(sessions) > 0 {
			a.activeSessionID = sessions[0].ID
		}
	} else if !archive {
		a.activeSessionID = id
	}
	a.wake()
}

func (a *App) deleteSession(id string) {
	store, ok := a.backend.(historyStore)
	if !ok {
		return
	}
	if err := store.DeleteSession(id); err != nil {
		a.report(err)
		return
	}
	a.confirmDeleteID = ""
	if a.split.has(id) {
		a.closePane(id)
	} else if a.activeSessionID == id {
		a.activeSessionID = ""
		if sessions := a.listedSessions(); len(sessions) > 0 {
			a.activeSessionID = sessions[0].ID
		}
	}
	a.wake()
}

func (a *App) launchSession(agent core.AgentKind) {
	wsID := a.selectedWorkspace
	if wsID == "" {
		if sess, ok := a.activeSession(); ok {
			wsID = sess.WorkspaceID
		} else if workspaces := a.backend.Workspaces(); len(workspaces) > 0 {
			wsID = workspaces[0].ID
		}
	}
	spec := core.LaunchSpec{Agent: agent, WorkspaceID: wsID, Cwd: a.opts.Workspace}
	if agent == core.AgentShell {
		spec.Title = i18n.T("herdr.pane.screen", "Terminal")
		if wsID != "" {
			spec.Cwd = "" // resolve the selected folder in the backend
		}
	}
	sess, err := a.backend.CreateSession(context.Background(), spec)
	a.launcherOpen = false
	if err != nil {
		a.launchErr = formatLaunchFailure(agent, err)
		a.wake()
		return
	}
	a.launchErr = nil
	a.openSession(sess.ID)
	a.SetViewMode(ViewChat)
}

// cleanSingleLine collapses newlines and excess spaces for compact single-line previews.
func cleanSingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
