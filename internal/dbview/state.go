package dbview

import (
	"slices"
	"strings"
	"time"

	"github.com/Ciao1019/ArcMD/internal/database"
	"github.com/egoist/mygo/ui"
)

// Record open modes matching ViewConfig.OpenMode.
const (
	OpenSidePeek   = "side"
	OpenCenterPeek = "center"
	OpenFullPage   = "full"
)

// Options wires the database view to host app persistence, record opening,
// trash handling, and notifications without coupling dbview to app/editor.
type Options struct {
	ReadOnly             bool
	Embedded             bool
	HideViewTabs         bool
	Compact              bool
	Now                  time.Time
	LoadImage            func(recPath, imgURL string) *ui.Bitmap
	OnChanged            func(affectedPaths []string)
	OnRenameTitle        func(newTitle string) error
	OnOpenRecord         func(rec *database.Record, mode string)
	OnOpenRelationTarget func(targetDB, ref string)
	ListSpaceDBs         func() []database.SpaceDBInfo
	OnTrashRecords       func(backingPaths []string)
	OnOpenURL            func(rawURL string)
	OnNotify             func(msg string)
	OnAfterCreate        func(rec *database.Record)
	OnPropsToggle        func(collapsed bool)
}

// State holds all transient UI state for one open database view or page
// properties panel.
type State struct {
	Store             *database.Store
	selectionRevision *ui.Signal[uint64]
	categoryRevision  *ui.Signal[uint64]
	formValidation    *ui.Signal[uint64]
	formReset         *ui.Signal[uint64]

	LocalView   bool
	LocalViewID *ui.Signal[string]

	SearchOpen *ui.Signal[bool]

	SearchQuery *ui.Signal[string]

	searchFocusPending bool

	FilterOpen *ui.Signal[bool]

	SortOpen *ui.Signal[bool]

	GroupOpen *ui.Signal[bool]

	PropsOpen *ui.Signal[bool]

	LayoutOpen *ui.Signal[bool]

	NewViewOpen *ui.Signal[bool]

	AddPropOpen *ui.Signal[bool]

	NewPropName  string
	NewPropType  database.PropertyType
	NewViewName  string
	NewViewType  database.ViewType
	RenameViewID *ui.Signal[string]

	RenameViewText    string
	RenameViewPending bool

	EditingTitle *ui.Signal[bool]

	TitleDraft        string
	TitleFocusPending bool

	FocusRow int
	FocusCol int

	Editing *ui.Signal[bool]

	EditRecordID *ui.Signal[string]

	EditPropID *ui.Signal[string]

	EditText         string
	EditFocusPending bool
	EditWasFocused   bool

	EditPopoverOpen *ui.Signal[bool]

	ActivePopoverRecordID *ui.Signal[string]

	ActivePopoverPropID *ui.Signal[string]

	EditOptionQuery     string
	EditDateCursor      time.Time
	EditDateStart       string
	EditDateEnd         string
	EditDateHasEnd      bool
	EditDateIncludeTime bool
	EditDateEditingEnd  bool
	EditListItemDraft   string

	SelectedIDs map[string]bool

	RowScroll            *ui.ListElement[tableItem, string]
	RowScrollPosition    *ui.ScrollState
	TableScrollX         *ui.ScrollState
	TableColMenuPropID   string
	TableColMenuOpen     bool
	TableRowMenuRecordID string
	TableRowMenuOpen     bool
	TabScroll            *ui.ScrollState
	BoardScrollX         *ui.ScrollState
	BoardScrollY         *ui.ScrollState
	ListScroll           *ui.ListElement[tableItem, string]
	ListScrollPosition   *ui.ScrollState
	GalleryScroll        *ui.ScrollState

	AddingGroup *ui.Signal[bool]

	NewGroupName         string
	NewGroupFocusPending bool

	BoardAssigneeFilter *ui.Signal[string]

	BoardFocusedCardID  string
	boardFocusSig       *ui.Signal[string]
	BoardFocusPending   bool
	BoardRenamingColKey *ui.Signal[string]

	BoardRenamingColDraft   string
	BoardRenamingColPending bool

	CalendarCursor *ui.Signal[time.Time]

	CalendarMiniMonth *ui.Signal[time.Time]

	CalendarHiddenCats        map[string]bool
	CalendarAutoUnschedViewID string
	calZeroWidthRetriedKey    string
	CalendarUnscheduledOpen   *ui.Signal[bool]

	CalendarOverflowDay  string
	CalendarOverflowOpen *ui.Signal[bool]

	CalendarScroll          *ui.ScrollState
	CalendarTimeScroll      *ui.ScrollState
	CalendarTimeScrolledKey string
	CalendarYearScroll      *ui.ScrollState
	CalendarAgendaScroll    *ui.ScrollState
	CalendarUnschedScroll   *ui.ScrollState
	CalendarDetailOpen      *ui.Signal[bool]

	CalendarDetailRecordID    string
	calAnchors                map[string][]calendarAnchor
	calAnchorRevision         *ui.Signal[uint64]
	CalendarDetailAnchorKey   *ui.Signal[string]
	CalendarDetailTitleDraft  string
	CalendarDetailPickerOpen  *ui.Signal[bool]
	CalendarDetailEditingEnd  *ui.Signal[bool]
	CalendarDetailPickerMonth *ui.Signal[time.Time]
	CalendarDetailHourScroll  *ui.ScrollState
	CalendarDetailMinScroll   *ui.ScrollState

	CalendarDragActive    bool
	CalendarDragRecordID  string
	CalendarDragMode      uint8
	CalendarDragDX        float32
	CalendarDragDY        float32
	CalendarDragMoved     bool
	CalendarDragOrigStart time.Time
	CalendarDragOrigEnd   time.Time
	CalendarDragOrigVal   database.DateValue

	TimelineScrollX           *ui.ScrollState
	TimelineRowScroll         *ui.ListElement[tableItem, string]
	TimelineRowScrollPosition *ui.ScrollState
	TimelineTableWidth        float32
	TimelineCenteredKey       string
	TimelineUnscheduledOpen   *ui.Signal[bool]

	TimelineDragActive     bool
	TimelineDragRecordID   string
	TimelineDragMode       uint8
	TimelineDragDX         float32
	TimelineDragMoved      bool
	TimelineDragOrigStart  time.Time
	TimelineDragOrigEnd    time.Time
	TimelineDragOrigVal    database.DateValue
	TimelineDragOrigEndVal database.DateValue

	FeedScroll     *ui.ScrollState
	FeedQuickDraft string

	FormScroll   *ui.ScrollState
	FormEditMode *ui.Signal[bool]

	FormViewID         string
	FormDraft          map[string]database.Value
	FormTextDrafts     map[string]*string
	FormDateEndDrafts  map[string]*string
	FormErrors         map[string]string
	FormSubmittedTitle *ui.Signal[string]

	FormLastRecordID    string
	FormTitleDraft      string
	FormDescDraft       string
	FormSubmitTextDraft string

	RenamingPropID *ui.Signal[string]

	RenamingPropText    string
	RenamingPropPending bool

	FilterDrafts map[string]string

	ColorRulesOpen *ui.Signal[bool]

	ColorRuleDrafts map[string]*string

	TemplatesOpen *ui.Signal[bool]

	EditingTemplateID *ui.Signal[string]

	TplNameDraft   string
	TplIconDraft   string
	TplBodyDraft   string
	TplStatusDraft string
	TplPropDrafts  map[string]*string

	EditPropOpen *ui.Signal[bool]

	ConfigPropID *ui.Signal[string]

	EditFormulaExpr      *ui.Signal[string]
	EditRelationBackName string
	RelationQuery        *ui.Signal[string]

	colResizeProp *ui.Signal[string]
	colResizeW    *ui.Signal[float32]
	dragRev       *ui.Signal[uint64]
	RootHandle    ui.Element
	focusPending  bool
	Motion        dbMotionState
	BoardDrag     boardDragState
}

// NewState initializes UI state backed by store.
func NewState(store *database.Store) *State {
	return &State{
		selectionRevision: ui.NewSignal(uint64(0)), categoryRevision: ui.NewSignal(uint64(0)), formValidation: ui.NewSignal(uint64(0)), formReset: ui.NewSignal(uint64(0)),
		CalendarMiniMonth:         ui.NewSignal(time.Time{}),
		CalendarCursor:            ui.NewSignal(time.Time{}),
		TimelineUnscheduledOpen:   ui.NewSignal(false),
		CalendarUnscheduledOpen:   ui.NewSignal(false),
		FormSubmittedTitle:        ui.NewSignal(""),
		FormEditMode:              ui.NewSignal(false),
		AddingGroup:               ui.NewSignal(false),
		BoardRenamingColKey:       ui.NewSignal(""),
		boardFocusSig:             ui.NewSignal(""),
		colResizeProp:             ui.NewSignal(""),
		colResizeW:                ui.NewSignal(float32(0)),
		dragRev:                   ui.NewSignal(uint64(0)),
		BoardAssigneeFilter:       ui.NewSignal(""),
		ConfigPropID:              ui.NewSignal(""),
		EditingTemplateID:         ui.NewSignal(""),
		LocalViewID:               ui.NewSignal(""),
		RenameViewID:              ui.NewSignal(""),
		RenamingPropID:            ui.NewSignal(""),
		ActivePopoverPropID:       ui.NewSignal(""),
		ActivePopoverRecordID:     ui.NewSignal(""),
		EditPropID:                ui.NewSignal(""),
		EditRecordID:              ui.NewSignal(""),
		Editing:                   ui.NewSignal(false),
		CalendarOverflowOpen:      ui.NewSignal(false),
		CalendarDetailOpen:        ui.NewSignal(false),
		EditPopoverOpen:           ui.NewSignal(false),
		EditPropOpen:              ui.NewSignal(false),
		TemplatesOpen:             ui.NewSignal(false),
		ColorRulesOpen:            ui.NewSignal(false),
		AddPropOpen:               ui.NewSignal(false),
		NewViewOpen:               ui.NewSignal(false),
		LayoutOpen:                ui.NewSignal(false),
		PropsOpen:                 ui.NewSignal(false),
		GroupOpen:                 ui.NewSignal(false),
		SortOpen:                  ui.NewSignal(false),
		FilterOpen:                ui.NewSignal(false),
		EditingTitle:              ui.NewSignal(false),
		EditFormulaExpr:           ui.NewSignal(""),
		RelationQuery:             ui.NewSignal(""),
		CalendarDetailPickerOpen:  ui.NewSignal(false),
		CalendarDetailEditingEnd:  ui.NewSignal(false),
		CalendarDetailPickerMonth: ui.NewSignal(time.Time{}),
		calAnchors:                make(map[string][]calendarAnchor),
		calAnchorRevision:         ui.NewSignal(uint64(0)),
		CalendarDetailAnchorKey:   ui.NewSignal(""),
		SearchQuery:               ui.NewSignal(""),
		SearchOpen:                ui.NewSignal(false),
		Store:                     store,
		TableScrollX:              ui.NewScrollState(),
		TabScroll:                 ui.NewScrollState(),
		BoardScrollX:              ui.NewScrollState(),
		BoardScrollY:              ui.NewScrollState(),
		GalleryScroll:             ui.NewScrollState(),
		CalendarScroll:            ui.NewScrollState(),
		CalendarTimeScroll:        ui.NewScrollState(),
		CalendarYearScroll:        ui.NewScrollState(),
		CalendarAgendaScroll:      ui.NewScrollState(),
		CalendarUnschedScroll:     ui.NewScrollState(),
		CalendarDetailHourScroll:  ui.NewScrollState(),
		CalendarDetailMinScroll:   ui.NewScrollState(),
		TimelineScrollX:           ui.NewScrollState(),
		FeedScroll:                ui.NewScrollState(),
		FormScroll:                ui.NewScrollState(),
		RowScrollPosition:         ui.NewScrollState(),
		ListScrollPosition:        ui.NewScrollState(),
		TimelineRowScrollPosition: ui.NewScrollState(),
		FocusRow:                  -1,
		FocusCol:                  -1,
		NewPropType:               database.PropText,
		NewViewType:               database.ViewTable,
		SelectedIDs:               make(map[string]bool),
		CalendarHiddenCats:        make(map[string]bool),
		FilterDrafts:              make(map[string]string),
		FormDraft:                 make(map[string]database.Value),
		FormTextDrafts:            make(map[string]*string),
		FormDateEndDrafts:         make(map[string]*string),
		FormErrors:                make(map[string]string),
		ColorRuleDrafts:           make(map[string]*string),
		TplPropDrafts:             make(map[string]*string),
	}
}

// Focus gives the database its shortcuts, including when its tab mounts next.
func (s *State) Focus() {
	if s.RootHandle.Valid() {
		s.RootHandle.Focus()
		return
	}
	s.focusPending = true
}

// RequestFocus schedules focus for the next View mount, e.g. when a mode switch
// (such as entering or leaving focus mode) remounts the database subtree.
func (s *State) RequestFocus() {
	s.focusPending = true
}

// ClearPendingFocus cancels a deferred focus request, e.g. when another mode
// such as the Library takes focus before the next mount runs.
func (s *State) ClearPendingFocus() {
	s.focusPending = false
}

// Version returns the store's revision so autosave can track database changes.
func (s *State) Version() uint64 {
	if s == nil || s.Store == nil {
		return 0
	}
	return s.Store.Revision()
}

// Revision returns the store's revision.
func (s *State) Revision() uint64 { return s.Version() }

// ActiveView returns a copy of the currently active ViewConfig, or nil.
func (s *State) ActiveView() *database.ViewConfig {
	if s == nil || s.Store == nil {
		return nil
	}
	return s.activeViewFrom(s.Store.SchemaSnapshot())
}

func (s *State) activeViewFrom(db *database.Database) *database.ViewConfig {
	if s == nil || db == nil {
		return nil
	}
	if s.LocalView && s.LocalViewID.Peek() != "" {
		if v, idx := db.ViewByID(s.LocalViewID.Peek()); idx >= 0 {
			cp := v.Clone()
			return &cp
		}
	}
	if db.ActiveView != "" {
		if v, idx := db.ViewByID(db.ActiveView); idx >= 0 {
			cp := v.Clone()
			return &cp
		}
	}
	if len(db.Views) > 0 {
		cp := db.Views[0].Clone()
		return &cp
	}
	return nil
}

// ActiveViewID returns the ID of the currently active view, or "".
func (s *State) ActiveViewID() string {
	if v := s.ActiveView(); v != nil {
		return v.ID
	}
	return ""
}

// SetActiveView switches the active view tab and cancels active inline editing.
func (s *State) SetActiveView(viewID string) {
	if s == nil || s.Store == nil {
		return
	}
	s.CancelEdit()
	s.CloseToolbarPopovers()
	s.FocusRow, s.FocusCol = -1, -1
	s.FormSubmittedTitle.Set("")
	s.calZeroWidthRetriedKey = ""
	s.Motion.drag = dbDragPreview{}
	s.Motion.settle = dbDragSettle{}
	s.Motion.suppressOverlay = false
	s.BoardDrag.reset()
	if s.LocalView {
		s.LocalViewID.Set(viewID)
		return
	}
	_ = s.Store.SetActiveView(viewID)
}

// CloseToolbarPopovers dismisses all toolbar popovers.
func (s *State) CloseToolbarPopovers() {
	s.FilterOpen.Set(false)
	s.SortOpen.Set(false)
	s.GroupOpen.Set(false)
	s.PropsOpen.Set(false)
	s.LayoutOpen.Set(false)
	s.NewViewOpen.Set(false)
	s.AddPropOpen.Set(false)
	s.ColorRulesOpen.Set(false)
	s.TemplatesOpen.Set(false)
	s.EditPropOpen.Set(false)
	s.AddingGroup.Set(false)
	s.BoardRenamingColKey.Set("")
	s.TableColMenuOpen = false
	s.TableColMenuPropID = ""
	s.TableRowMenuOpen = false
	s.TableRowMenuRecordID = ""
	s.CalendarOverflowOpen.Set(false)
	s.CalendarDetailOpen.Set(false)
	s.CalendarDetailPickerOpen.Set(false)
	s.CalendarDragActive = false
	s.TimelineDragActive = false
}

// OpenPropertyConfig opens the configuration popover for prop.
func (s *State) OpenPropertyConfig(prop database.Property) {
	s.CloseToolbarPopovers()
	s.EditPopoverOpen.Set(false)
	s.EditPropOpen.Set(true)
	s.ConfigPropID.Set(prop.ID)
	if prop.Formula != nil {
		s.EditFormulaExpr.Set(prop.Formula.Expression)
	} else {
		s.EditFormulaExpr.Set("")
	}
	s.EditRelationBackName = ""
}

// StartEditCell opens inline text editing for (recordID, propID).
func (s *State) StartEditCell(recordID, propID, initial string) {
	s.CloseToolbarPopovers()
	s.EditPopoverOpen.Set(false)
	s.ActivePopoverRecordID.Set("")
	s.ActivePopoverPropID.Set("")
	s.EditText = initial
	s.EditFocusPending = true
	s.EditWasFocused = false
	s.EditRecordID.Set(recordID)
	s.EditPropID.Set(propID)
	s.Editing.Set(true)
}

// OpenCellPopover opens the anchored property popover for (recordID, propID).
func (s *State) OpenCellPopover(rec *database.Record, prop database.Property, now time.Time) {
	if rec == nil {
		return
	}
	s.CloseToolbarPopovers()
	s.Editing.Set(false)
	s.EditRecordID.Set("")
	s.EditPropID.Set("")
	s.EditWasFocused = false
	s.EditPopoverOpen.Set(true)
	s.ActivePopoverRecordID.Set(rec.ID)
	s.ActivePopoverPropID.Set(prop.ID)
	s.EditOptionQuery = ""
	s.EditListItemDraft = ""
	s.EditDateEditingEnd = false

	if prop.Type == database.PropDate {
		if now.IsZero() {
			now = time.Now()
		}
		v := rec.ValueFor(prop)
		s.EditDateStart = v.Date.Start
		s.EditDateEnd = v.Date.End
		s.EditDateHasEnd = v.Date.End != ""
		s.EditDateIncludeTime = v.Date.IncludeTime
		if t, _, ok := database.ParseDateString(v.Date.Start, now.Location()); ok {
			s.EditDateCursor = t
		} else {
			s.EditDateCursor = now
		}
	}
}

// CancelEdit aborts any active inline text edit or cell popover without saving.
func (s *State) CancelEdit() {
	s.Editing.Set(false)
	s.EditRecordID.Set("")
	s.EditPropID.Set("")
	s.EditText = ""
	s.EditFocusPending = false
	s.EditWasFocused = false
	s.EditPopoverOpen.Set(false)
	s.ActivePopoverRecordID.Set("")
	s.ActivePopoverPropID.Set("")
	s.EditOptionQuery = ""
	s.EditListItemDraft = ""
}

// CommitTextEdit saves the active inline text edit into Store and notifies Options.
func (s *State) CommitTextEdit(opts Options) {
	if !s.Editing.Peek() || s.Store == nil {
		s.CancelEdit()
		return
	}
	recID := s.EditRecordID.Peek()
	propID := s.EditPropID.Peek()
	raw := s.EditText
	s.Editing.Set(false)
	s.EditRecordID.Set("")
	s.EditPropID.Set("")
	s.EditFocusPending = false
	s.EditWasFocused = false

	db := s.Store.SchemaSnapshot()
	if db == nil {
		return
	}
	prop, idx := db.PropertyByID(propID)
	if idx < 0 {
		return
	}
	val := database.CoerceValue(*prop, database.TextValue(raw))
	if prop.Type == database.PropTitle {
		val = database.TextValue(strings.TrimSpace(raw))
	}
	affected, err := s.Store.SetCell(recID, propID, val)
	if err != nil {
		if opts.OnNotify != nil {
			opts.OnNotify(err.Error())
		}
		return
	}
	if opts.OnChanged != nil {
		opts.OnChanged(affected)
	}
}

func (s *State) selectRecord(id string, selected bool) {
	if selected == s.SelectedIDs[id] {
		return
	}
	if selected {
		s.SelectedIDs[id] = true
	} else {
		delete(s.SelectedIDs, id)
	}
	s.selectionRevision.Set(s.selectionRevision.Peek() + 1)
}

// ClearSelection clears multi-row selection.
func (s *State) ClearSelection() {
	if len(s.SelectedIDs) > 0 {
		clear(s.SelectedIDs)
		s.selectionRevision.Set(s.selectionRevision.Peek() + 1)
	}
}

// SelectedRecords returns the currently checked records in display order.
func (s *State) SelectedRecords(rows []*database.Record) []*database.Record {
	if len(s.SelectedIDs) == 0 {
		return nil
	}
	var out []*database.Record
	for _, r := range rows {
		if r != nil && s.SelectedIDs[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

func (s *State) setCellAndNotify(recID, propID string, val database.Value, opts Options) bool {
	if s == nil || s.Store == nil || opts.ReadOnly {
		return false
	}
	affected, err := s.Store.SetCell(recID, propID, val)
	if err != nil {
		if opts.OnNotify != nil {
			opts.OnNotify(err.Error())
		}
		return false
	}
	if opts.OnChanged != nil {
		opts.OnChanged(affected)
	}
	return true
}

func ensureOptionColor(idx int) string {
	colors := database.OptionColors[1:] // skip "default" for new colorful tags
	return colors[idx%len(colors)]
}

func toggleStringInSlice(xs []string, item string) []string {
	if i := slices.Index(xs, item); i >= 0 {
		return slices.Delete(xs, i, i+1)
	}
	return append(xs, item)
}
