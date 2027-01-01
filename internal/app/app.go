// Package app is Godis's native interface: the window, its signals and the
// state that connects the Redis layer to the views.
package app

import (
	"context"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"godis/internal/redisx"
	"godis/internal/tree"
	"godis/internal/updatecheck"
)

// TreeNode is the UI's mirror of one node of the key tree. Structure
// (name, path, depth) is plain and fixed once created; what changes while
// loading lives in signals, so only the rows that read them repaint.
type TreeNode struct {
	id          string
	scopeID     string
	path        string
	name        string
	depth       int
	prefix      string
	hasChildren bool
	isKey       bool
	synthetic   bool

	state   *ui.Signal[tree.State]
	errText *ui.Signal[string]
	count   *ui.Signal[string]
	more    *ui.Signal[bool]
	flavor  *ui.Signal[string] // scope, namespace, both, key
	keyType *ui.Signal[string] // filled in when the type is known

	Kids []*TreeNode
}

// consoleEntry is one command typed in the console and its reply.
type consoleEntry struct {
	Seq int
	Cmd string
	Out string
	Err bool
}

// maxKeysPage caps how far "load more" grows the key list.
const maxKeysPage = 5000

// App is the window's state. One App serves one window.
type App struct {
	c    *ui.Context
	save func([]redisx.Profile) error

	// connections
	profiles *ui.Signal[[]redisx.Profile]
	activeID *ui.Signal[string]

	// dialog state
	dlgOpen      *ui.Signal[bool]
	dlgEdit      *redisx.Profile
	dlgProbeText *ui.Signal[string]
	dlgProbeOK   *ui.Signal[bool]
	probeSeq     int // a probe's result is shown only if it is still the latest

	// session
	connecting  *ui.Signal[bool]
	connected   *ui.Signal[bool]
	connErr     *ui.Signal[string]
	writable    *ui.Signal[bool]
	nameLabel   *ui.Signal[string]
	modeLabel   *ui.Signal[string]
	addrLabel   *ui.Signal[string]
	serverLabel *ui.Signal[string]
	progress    *ui.Signal[tree.Progress]
	totalKeys   *ui.Signal[int]
	loadErr     *ui.Signal[string]
	// scan warnings: nodes or the key list walking a large keyspace;
	// stopping any of them is one click away. The banner shows the first
	// pending warning and the rest are counted.
	warns         []scanWarn
	warnOpen      *ui.Signal[bool]
	warnKind      *ui.Signal[string]
	warnName      *ui.Signal[string]
	warnCount     *ui.Signal[int]
	warnMore      *ui.Signal[int]
	conn          *redisx.Conn
	loader        *tree.Loader
	sessionCtx    context.Context
	sessionCancel context.CancelFunc
	loaderCancel  context.CancelFunc
	activeGen     int
	mode          redisx.Mode
	autoDepth     int
	concurrency   int
	concTimer     *time.Timer // pending save of a concurrency change
	sep           string
	scopeByID     map[string]redisx.Scope
	scopeCounts   map[string]int

	// loading queue popover and live concurrency
	queue     *ui.Signal[tree.QueueInfo]
	queueOpen *ui.Signal[bool]
	concFlow  *ui.Signal[float64]

	// command console
	consoleOpen     *ui.Signal[bool]
	consoleInput    *ui.Signal[string]
	consoleOut      *ui.Signal[[]consoleEntry]
	consoleBusy     *ui.Signal[bool]
	consoleSeq      int
	consoleHist     []string
	consoleIdx      int
	consoleHistID   string         // profile ID the loaded history belongs to
	consoleHistPath string         // override for tests; empty uses redisx.HistoryPath()
	consoleHistTmr  *time.Timer    // debounced save of the history file
	consoleHistory  redisx.History // cached file contents

	// tree
	nodes     map[string]*TreeNode
	rootNodes []*TreeNode
	roots     *ui.Signal[[]*TreeNode]
	open      *ui.Set[string]
	selNode   *ui.Signal[string]

	// key list
	curScope    redisx.Scope
	keys        *ui.Signal[[]redisx.KeySummary]
	keysLoading *ui.Signal[bool]
	keysErr     *ui.Signal[string]
	keysTitle   *ui.Signal[string]
	keysMore    *ui.Signal[bool]
	keysPrefix  *ui.Signal[string]
	keyScan     *redisx.KeyScan // open key-list scan, continued by load more
	keysSeq     int
	keysLimit   int
	pageSize    int
	keysQuery   string      // filter, mode and type the current key list was loaded with
	keysMode    string      //
	keysType    string      //
	filterTimer *time.Timer // pending reload after a filter change
	selKey      *ui.Signal[string]
	filter      *ui.Signal[string]
	searchMode  *ui.Signal[string] // literal, glob or regex
	typeFilter  *ui.Signal[string] // key type shown in the list: "" all

	// value
	val        *ui.Signal[*redisx.KeyValue]
	valVersion *ui.Signal[int]
	valLoading *ui.Signal[bool]
	valErr     *ui.Signal[string]
	valSeq     int
	curKey     string
	strDraft   *ui.Signal[string]
	formA      *ui.Signal[string] // hash field, zset member, list push value, set member
	formB      *ui.Signal[string] // hash value, zset score, list index
	formC      *ui.Signal[string] // list new value

	// key operations
	renameOpen   *ui.Signal[bool]
	renameInput  *ui.Signal[string]
	renameErr    *ui.Signal[string]
	copyOpen     *ui.Signal[bool]
	copyInput    *ui.Signal[string]
	copyErr      *ui.Signal[string]
	selKeys      *ui.Set[string] // scope-qualified selection IDs
	lastSelRef   string          // anchor of the last Shift range selection
	batchDelOpen *ui.Signal[bool]

	// stream entries (XADD)
	streamAddOpen *ui.Signal[bool]
	streamID      *ui.Signal[string]
	streamFields  *ui.Signal[string]
	streamAddErr  *ui.Signal[string]

	// importing and exporting connections
	exportOpen *ui.Signal[bool]
	exportErr  *ui.Signal[string]
	importOpen *ui.Signal[bool]
	importErr  *ui.Signal[string]

	// connection health
	heartbeat    time.Duration
	reconnecting *ui.Signal[bool]

	// small dialogs
	confirmWrite *ui.Signal[bool]
	newKeyOpen   *ui.Signal[bool]
	newKeyErr    *ui.Signal[string]
	newKeyScope  redisx.Scope
	ttlOpen      *ui.Signal[bool]
	ttlInput     *ui.Signal[string]
	deleteOpen   *ui.Signal[bool]
	delProfOpen  *ui.Signal[bool]
	delProfName  *ui.Signal[string]
	pendingDel   *redisx.Profile

	// split sizes remembered between sessions
	sideWidth  *ui.Signal[float32]
	treeWidth  *ui.Signal[float32]
	keysWidth  *ui.Signal[float32]
	layoutSave func(redisx.Layout) error
	layoutTmr  *time.Timer

	// keyTypes indexes the type of every key in the current key list by
	// scope-qualified id, so tree rows do not scan the list on each render.
	keyTypes map[string]string
	// keysRev bumps whenever keys is replaced, so cached filter rows can
	// tell that the underlying key list changed.
	keysRev int
	// filterCacheKey identifies the cached filtered tree rows.
	filterCacheKey string

	// valScroll keeps where the value pane was scrolled across reloads of
	// the same key, so editing one field of a big collection does not send
	// it back to the top.
	valScroll *ui.ScrollState

	// startupNotice is shown once as a toast when the view is built, for
	// problems found while loading the saved connections.
	startupNotice string

	// checkUpdates queries the release feed from About; nil when this
	// install updates another way (Homebrew), in which case updateNote
	// tells the user what to run instead.
	checkUpdates func(context.Context, string) (updatecheck.Result, error)
	updateNote   string
	// update dialog state: filled in when a newer release is found.
	updateBusy  *ui.Signal[bool]
	updateOpen  *ui.Signal[bool]
	updateTitle *ui.Signal[string]
	updateDesc  *ui.Signal[string]
	updateNotes *ui.Signal[string]
	updateURL   *ui.Signal[string]

	// ---- redesign state ----
	// themePref is "" (follow the desktop), "light" or "dark"; the theme
	// button pins one and the choice lives for the session.
	themePref *ui.Signal[string]
	// darkNow is the appearance the window resolved to when it was built
	// (or last toggled), so the theme button can pick its icon without
	// reading the window theme in a view body.
	darkNow bool
	// envTag is the environment of the active profile (local/staging/prod).
	envTag *ui.Signal[string]
	// formatter is how the string inspector shows the value: raw, json,
	// hex, base64 or gzip. fmtKey is the key the choice belongs to, so
	// switching keys picks a fresh default.
	formatter *ui.Signal[string]
	fmtKey    string
	// entryFilter narrows the entries of a collection shown on screen;
	// entryLoaded is how many of them the client-side pager shows (10 at
	// a time, like a cursor batch).
	entryFilter *ui.Signal[string]
	entryLoaded *ui.Signal[int]
	// entry preview dialog: clicking a collection value shows it in full
	entryOpen  *ui.Signal[bool]
	entryTitle *ui.Signal[string]
	entryMeta  *ui.Signal[string]
	entryValue *ui.Signal[string]
	// floating panels and menus
	aboutOpen      *ui.Signal[bool]
	donateOpen     *ui.Signal[bool]
	moreOpen       *ui.Signal[bool]
	keyMenuOpen    *ui.Signal[bool]
	dbMenuSignal   *ui.Signal[bool]
	connSwitchOpen *ui.Signal[bool]
	monitorOpen    *ui.Signal[bool]
	connMenu       *ui.Signal[string] // profile ID whose card menu is open
	connMenuOpen   *ui.Signal[bool]
	// server overview / server info card
	stats     *ui.Signal[serverStats]
	statsBusy *ui.Signal[bool]
	// copyDone marks the copy button as just used (check glyph for a moment).
	copyDone *ui.Signal[bool]
	// focusEditor focuses the value editor of the current key; set by the
	// inspector body, cleared when no editor is on screen.
	focusEditor  func()
	focusConsole func()
	focusFilter  func()
	// filterNodes are the key rows shown under the active scope while a
	// filter is on.
	filterNodes []*TreeNode
	filterByID  map[string]*TreeNode
	// transfer dialog: the JSON preview text, whether secrets are
	// redacted on export, and the text typed or loaded for import.
	ioRedact *ui.Signal[bool]
	ioText   *ui.Signal[string]
	// ioErr is the inline error of the import/export dialog.
	ioErr *ui.Signal[string]
}

// setIfChanged writes v into sig only when it differs from the current
// value: loading snapshots repeat most fields on every partial commit, and
// writing an equal value would repaint the rows that read the signal.
func setIfChanged[T comparable](sig *ui.Signal[T], v T) {
	if sig.Peek() != v {
		sig.Set(v)
	}
}

// scanWarn is one large-scan warning: a tree node scan ("tree") or the
// key list scan ("keys"). The banner shows the first pending warning and
// stops or dismisses them in order.
type scanWarn struct {
	Kind  string
	ID    string
	Name  string
	Count int
}

// serverStats is what the overview and the server info card show beyond
// the connection's own info.
type serverStats struct {
	Version          string
	UsedMemory       string
	ConnectedClients string
	Uptime           string
	TCPPort          string
	OpsPerSec        string
	Slowlog          []redisx.SlowEntry
	Updated          time.Time
}

// New makes the app state from saved profiles. save persists the profile
// list; nil uses redisx.SaveProfiles.
func New(initial []redisx.Profile, save func([]redisx.Profile) error) *App {
	if save == nil {
		save = redisx.SaveProfiles
	}
	if initial == nil {
		initial = []redisx.Profile{}
	}
	a := &App{
		save:           save,
		profiles:       ui.NewSignalFunc(initial, nil),
		activeID:       ui.NewSignal(""),
		dlgOpen:        ui.NewSignal(false),
		dlgProbeText:   ui.NewSignal(""),
		dlgProbeOK:     ui.NewSignal(false),
		connecting:     ui.NewSignal(false),
		connected:      ui.NewSignal(false),
		connErr:        ui.NewSignal(""),
		writable:       ui.NewSignal(false),
		nameLabel:      ui.NewSignal(""),
		modeLabel:      ui.NewSignal(""),
		addrLabel:      ui.NewSignal(""),
		serverLabel:    ui.NewSignal(""),
		progress:       ui.NewSignal(tree.Progress{}),
		totalKeys:      ui.NewSignal(0),
		loadErr:        ui.NewSignal(""),
		warnOpen:       ui.NewSignal(false),
		warnKind:       ui.NewSignal(""),
		warnName:       ui.NewSignal(""),
		warnCount:      ui.NewSignal(0),
		warnMore:       ui.NewSignal(0),
		queue:          ui.NewSignalFunc(tree.QueueInfo{}, nil),
		queueOpen:      ui.NewSignal(false),
		concFlow:       ui.NewSignal[float64](0),
		consoleOpen:    ui.NewSignal(false),
		consoleInput:   ui.NewSignal(""),
		consoleOut:     ui.NewSignalFunc([]consoleEntry{}, slices.Equal),
		consoleBusy:    ui.NewSignal(false),
		consoleIdx:     -1,
		pageSize:       500,
		scopeByID:      map[string]redisx.Scope{},
		keyTypes:       map[string]string{},
		nodes:          map[string]*TreeNode{},
		roots:          ui.NewSignalFunc([]*TreeNode{}, nil),
		open:           ui.NewSet[string](),
		selNode:        ui.NewSignal(""),
		keys:           ui.NewSignalFunc([]redisx.KeySummary{}, slices.Equal),
		keysLoading:    ui.NewSignal(false),
		keysErr:        ui.NewSignal(""),
		keysTitle:      ui.NewSignal(""),
		keysMore:       ui.NewSignal(false),
		keysPrefix:     ui.NewSignal(""),
		selKey:         ui.NewSignal(""),
		filter:         ui.NewSignal(""),
		searchMode:     ui.NewSignal(redisx.SearchLiteral),
		typeFilter:     ui.NewSignal(""),
		val:            ui.NewSignal[*redisx.KeyValue](nil),
		valVersion:     ui.NewSignal(0),
		valLoading:     ui.NewSignal(false),
		valErr:         ui.NewSignal(""),
		strDraft:       ui.NewSignal(""),
		formA:          ui.NewSignal(""),
		formB:          ui.NewSignal(""),
		formC:          ui.NewSignal(""),
		renameOpen:     ui.NewSignal(false),
		renameInput:    ui.NewSignal(""),
		renameErr:      ui.NewSignal(""),
		copyOpen:       ui.NewSignal(false),
		copyInput:      ui.NewSignal(""),
		copyErr:        ui.NewSignal(""),
		streamAddOpen:  ui.NewSignal(false),
		streamID:       ui.NewSignal("*"),
		streamFields:   ui.NewSignal(""),
		streamAddErr:   ui.NewSignal(""),
		selKeys:        ui.NewSet[string](),
		exportOpen:     ui.NewSignal(false),
		exportErr:      ui.NewSignal(""),
		importOpen:     ui.NewSignal(false),
		importErr:      ui.NewSignal(""),
		batchDelOpen:   ui.NewSignal(false),
		reconnecting:   ui.NewSignal(false),
		confirmWrite:   ui.NewSignal(false),
		newKeyOpen:     ui.NewSignal(false),
		newKeyErr:      ui.NewSignal(""),
		ttlOpen:        ui.NewSignal(false),
		ttlInput:       ui.NewSignal(""),
		deleteOpen:     ui.NewSignal(false),
		delProfOpen:    ui.NewSignal(false),
		delProfName:    ui.NewSignal(""),
		sideWidth:      ui.NewSignal[float32](340),
		treeWidth:      ui.NewSignal[float32](300),
		keysWidth:      ui.NewSignal[float32](280),
		valScroll:      ui.NewScrollState(),
		themePref:      ui.NewSignal(""),
		envTag:         ui.NewSignal("local"),
		formatter:      ui.NewSignal("raw"),
		entryFilter:    ui.NewSignal(""),
		entryLoaded:    ui.NewSignal(10),
		entryOpen:      ui.NewSignal(false),
		entryTitle:     ui.NewSignal(""),
		entryMeta:      ui.NewSignal(""),
		entryValue:     ui.NewSignal(""),
		aboutOpen:      ui.NewSignal(false),
		donateOpen:     ui.NewSignal(false),
		moreOpen:       ui.NewSignal(false),
		keyMenuOpen:    ui.NewSignal(false),
		connSwitchOpen: ui.NewSignal(false),
		monitorOpen:    ui.NewSignal(false),
		connMenu:       ui.NewSignal(""),
		connMenuOpen:   ui.NewSignal(false),
		stats:          ui.NewSignalFunc(serverStats{}, nil),
		statsBusy:      ui.NewSignal(false),
		copyDone:       ui.NewSignal(false),
		ioRedact:       ui.NewSignal(true),
		ioText:         ui.NewSignal(""),
		ioErr:          ui.NewSignal(""),
		updateBusy:     ui.NewSignal(false),
		updateOpen:     ui.NewSignal(false),
		updateTitle:    ui.NewSignal(""),
		updateDesc:     ui.NewSignal(""),
		updateNotes:    ui.NewSignal(""),
		updateURL:      ui.NewSignal(""),
	}
	return a
}

// SetLayout applies the pane widths saved from an earlier session. A zero
// width keeps the default; values outside what the splits allow are
// clamped so a hand-edited or outdated file cannot break the layout.
func (a *App) SetLayout(l redisx.Layout) {
	if l.SideWidth > 0 {
		a.sideWidth.Set(min(max(l.SideWidth, 260), 440))
	}
	if l.TreeWidth > 0 {
		a.treeWidth.Set(max(l.TreeWidth, 200))
	}
	if l.KeysWidth > 0 {
		a.keysWidth.Set(max(l.KeysWidth, 230))
	}
}

// Layout returns the pane widths as they are now.
func (a *App) Layout() redisx.Layout {
	return redisx.Layout{
		SideWidth: a.sideWidth.Peek(),
		TreeWidth: a.treeWidth.Peek(),
		KeysWidth: a.keysWidth.Peek(),
	}
}

// SetLayoutSaver sets where width changes are written; nil turns saving
// off, which is what tests use to stay off the user's config file.
func (a *App) SetLayoutSaver(save func(redisx.Layout) error) { a.layoutSave = save }

// SetUpdateChecker sets the action behind About's "Check for updates…"
// button: it receives the running version and returns the latest release.
// A nil fn hides the button and shows note instead, for installs whose
// updates belong to a package manager (Homebrew).
func (a *App) SetUpdateChecker(fn func(context.Context, string) (updatecheck.Result, error), note string) {
	a.checkUpdates = fn
	a.updateNote = note
}

// layoutSaveDelay lets a drag of a divider settle before the widths are
// written once.
const layoutSaveDelay = 300 * time.Millisecond

func (a *App) scheduleSaveLayout() {
	if a.layoutSave == nil {
		return
	}
	if a.layoutTmr != nil {
		a.layoutTmr.Stop()
	}
	c := a.c
	if c == nil {
		_ = a.layoutSave(a.Layout())
		return
	}
	a.layoutTmr = time.AfterFunc(layoutSaveDelay, func() {
		c.Post(func() {
			if a.layoutSave != nil {
				_ = a.layoutSave(a.Layout())
			}
		})
	})
}
func (a *App) OpenProfile(p redisx.Profile) { a.activate(p) }

// SetStartupNotice shows msg once as a toast when the view is built, for a
// problem found before the window existed (a corrupt connections file,
// for one). An empty msg shows nothing.
func (a *App) SetStartupNotice(msg string) { a.startupNotice = msg }

// ExpandNode opens a node of the tree as a click on its arrow does, which
// loads its children on demand. It is the programmatic form of the
// gesture, for automation and screenshots.
func (a *App) ExpandNode(id string) { a.open.Add(id) }

// activate connects to a profile, replacing any open session.
