package cli

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/krishnassh/gophertube/internal/services"
)

// Navigation outcomes. Every screen returns one of these (or a real error)
// instead of a tuple of booleans.
var (
	errBack = errors.New("back") // Esc: go up one level
	errQuit = errors.New("quit") // Ctrl+C: leave the program
)

// requireTools verifies the external programs gophertube cannot work without.
func requireTools(names ...string) error {
	var missing []string
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s not found on PATH", strings.Join(missing, ", "))
	}
	return nil
}

func run(m tea.Model) (tea.Model, error) {
	return tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
}

// withFooter puts footer on the last row of a screen h rows tall, leaving a
// blank row below it and at least one between it and the body, whatever
// height the footer wraps to.
func withFooter(body, footer string, h int) string {
	gap := h - 1 - lipgloss.Height(body) - lipgloss.Height(footer)
	return body + strings.Repeat("\n", max(2, gap+1)) + footer
}

func pad() string { return strings.Repeat(" ", margin) }

// cleanField makes a value safe to show on one line.
func cleanField(s string) string {
	return strings.TrimSpace(strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s))
}

func clip(s string, width int) string {
	if width < 1 {
		return ""
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

// ---------------------------------------------------------------- lists

// listRow is one choice. Preview, if set, draws the pane beside the list for
// this row; it may be slow, so it runs in the background.
type listRow struct {
	Label   string
	Preview func(width, height int) string
}

type listOpts struct {
	Title    string
	Rows     []listRow
	Cursor   int
	Filter   string
	NoFilter bool // a plain menu: no text box, just the choices
	Tab      bool // Tab ends the list with Key "tab"
	Banner   bool // show the big GOPHERTUBE above the list
	OnMove   func(row int)
}

type listResult struct {
	Index int // into Rows; -1 if nothing matched
	Key   string
	Query string
}

type previewMsg struct {
	key  string
	text string
}

type listModel struct {
	o          listOpts
	input      textinput.Model
	visible    []int // rows that match the filter
	cursor     int   // index into visible
	top        int
	w, h       int
	previews   map[string]string
	hasPreview bool
	banner     *textAnim
	bannerStr  string
	done       bool
	res        listResult
	err        error
}

func selectRow(o listOpts) (listResult, error) {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(o.Filter)
	in.Cursor.Style = S.Accent
	in.TextStyle = S.Text
	in.Focus()
	m := &listModel{o: o, input: in, previews: map[string]string{}}
	for _, r := range o.Rows {
		if r.Preview != nil {
			m.hasPreview = true
		}
	}
	m.refilter()
	if o.Cursor > 0 {
		for i, r := range m.visible {
			if r == o.Cursor {
				m.cursor = i
			}
		}
	}
	out, err := run(m)
	if err != nil {
		return listResult{}, err
	}
	fm := out.(*listModel)
	return fm.res, fm.err
}

func (m *listModel) refilter() {
	words := strings.Fields(strings.ToLower(m.input.Value()))
	m.visible = m.visible[:0]
	for i, r := range m.o.Rows {
		label := strings.ToLower(r.Label)
		ok := true
		for _, w := range words {
			if !strings.Contains(label, w) {
				ok = false
				break
			}
		}
		if ok {
			m.visible = append(m.visible, i)
		}
	}
	m.cursor, m.top = 0, 0
}

func (m *listModel) current() int {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return -1
	}
	return m.visible[m.cursor]
}

func (m *listModel) Init() tea.Cmd { return tea.Batch(textinput.Blink, m.banner.init()) }

func (m *listModel) bodyHeight() int { return max(3, m.h-6-m.bannerHeight()) }

// bannerHeight is the rows the banner takes, or 0 if it doesn't fit.
func (m *listModel) bannerHeight() int {
	if m.bannerStr == "" || m.h < 18 {
		return 0
	}
	return lipgloss.Height(m.bannerStr) + 1
}

func (m *listModel) previewWidth() int {
	if !m.hasPreview {
		return 0
	}
	return max(10, (m.w-margin)/2-2)
}

func (m *listModel) previewKey(row int) string {
	return fmt.Sprintf("%d/%d/%d", row, m.previewWidth(), m.bodyHeight())
}

// want starts drawing the preview of the highlighted row if it isn't yet.
func (m *listModel) want() tea.Cmd {
	row := m.current()
	if !m.hasPreview || row < 0 || m.w == 0 || m.o.Rows[row].Preview == nil {
		return nil
	}
	key := m.previewKey(row)
	if _, ok := m.previews[key]; ok {
		return nil
	}
	m.previews[key] = "" // asked for
	draw, w, h := m.o.Rows[row].Preview, m.previewWidth(), m.bodyHeight()
	return func() tea.Msg { return previewMsg{key, draw(w, h)} }
}

func (m *listModel) move(by int) tea.Cmd {
	if len(m.visible) == 0 {
		return nil
	}
	m.cursor = max(0, min(len(m.visible)-1, m.cursor+by))
	bh := m.bodyHeight()
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+bh {
		m.top = m.cursor - bh + 1
	}
	if m.o.OnMove != nil {
		if row := m.current(); row >= 0 {
			m.o.OnMove(row)
		}
	}
	return m.want()
}

func (m *listModel) finish(key string) tea.Cmd {
	m.done = true
	m.res = listResult{Index: m.current(), Key: key, Query: m.input.Value()}
	return tea.Quit
}

func (m *listModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case animTickMsg:
		return m, m.banner.update(msg)
	case tea.WindowSizeMsg:
		return m, m.resize(msg)
	case previewMsg:
		m.previews[msg.key] = msg.text
	case tea.KeyMsg:
		return m, m.key(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	}
	return m, nil
}

// bodyTop is the screen row the first row of the list is drawn on: a blank
// row, the banner if there is one, the prompt, and a blank row.
func (m *listModel) bodyTop() int { return 3 + m.bannerHeight() }

// mouse scrolls the list with the wheel and takes the row that is clicked.
func (m *listModel) mouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.move(-1)
	case tea.MouseButtonWheelDown:
		return m.move(1)
	case tea.MouseButtonLeft:
		left := margin
		if m.hasPreview { // the list is to the right of the preview
			left += m.previewWidth() + 4
		}
		line, row := msg.Y-m.bodyTop(), 0
		if msg.X < left || line < 0 || line >= m.bodyHeight() {
			return nil
		}
		if row = m.top + line; row >= len(m.visible) {
			return nil
		}
		m.cursor = row
		if m.o.OnMove != nil {
			m.o.OnMove(m.current())
		}
		return m.finish("")
	}
	return nil
}

// resize fits the list to a new window size. The banner animates when it is
// first drawn and stays as it is on later sizes.
func (m *listModel) resize(msg tea.WindowSizeMsg) tea.Cmd {
	first := m.w == 0
	m.w, m.h = msg.Width, msg.Height
	var anim tea.Cmd
	if m.o.Banner {
		if str := bannerFor(m.w); str != m.bannerStr {
			m.bannerStr = str
			if first {
				m.banner = bannerAnim(str)
				anim = m.banner.init()
			} else {
				m.banner = settled(str)
			}
		}
	}
	return tea.Batch(m.move(0), m.want(), anim)
}

// key handles a key press: leaving, moving the cursor, or typing in the filter.
func (m *listModel) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if m.o.NoFilter { // no filter to type in, so j and k move too
		switch k {
		case "k":
			k = "up"
		case "j":
			k = "down"
		}
	}
	switch k {
	case "ctrl+c":
		m.err = errQuit
		return tea.Quit
	case "esc":
		m.err = errBack
		return tea.Quit
	case "enter":
		return m.finish("")
	case "tab":
		if m.o.Tab {
			return m.finish("tab")
		}
	case "up", "ctrl+p":
		return m.move(-1)
	case "down", "ctrl+n":
		return m.move(1)
	case "pgup":
		return m.move(-m.bodyHeight())
	case "pgdown":
		return m.move(m.bodyHeight())
	case "home":
		return m.move(-len(m.visible))
	case "end":
		return m.move(len(m.visible))
	}
	if m.o.NoFilter {
		return nil
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.refilter()
		return tea.Batch(cmd, m.move(0))
	}
	return cmd
}

func (m *listModel) View() string {
	if m.w == 0 || m.done {
		return ""
	}
	bh := m.bodyHeight()
	pw := m.previewWidth()
	listW := m.w - margin*2
	if m.hasPreview {
		listW = m.w - margin - pw - 3 - 1
	}

	prompt := S.Accent.Render(m.o.Title+" > ") + m.input.View()
	if m.o.NoFilter {
		prompt = S.Accent.Render(m.o.Title)
	}
	var rows []string
	for i := m.top; i < min(len(m.visible), m.top+bh); i++ {
		label := cleanField(m.o.Rows[m.visible[i]].Label)
		if i == m.cursor {
			rows = append(rows, S.Accent.Render("▌ ")+clip(S.Bold.Render(label), listW-2))
		} else {
			rows = append(rows, "  "+clip(S.Text.Render(label), listW-2))
		}
	}
	if len(m.visible) == 0 {
		rows = append(rows, "  "+S.Muted.Render("no matches"))
	}
	list := lipgloss.NewStyle().Width(listW).Height(bh).Render(strings.Join(rows, "\n"))

	body := list
	if m.hasPreview {
		left := ""
		if row := m.current(); row >= 0 {
			left = m.previews[m.previewKey(row)]
		}
		left = lipgloss.NewStyle().Width(pw).Height(bh).MaxHeight(bh).Render(left)
		bar := S.Muted.Render(strings.TrimRight(strings.Repeat(" │\n", bh), "\n"))
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, bar, " ", list)
	}

	hint := "enter or click select  ·  esc back"
	if m.o.Tab {
		hint += "  ·  tab more results"
	}
	if !m.o.NoFilter {
		hint += fmt.Sprintf("  ·  %d/%d", len(m.visible), len(m.o.Rows))
	}
	top := "\n"
	if m.bannerHeight() > 0 {
		top += indent(m.banner.frame(S.Accent.Render(m.bannerStr))) + "\n\n"
	}
	return withFooter(top+pad()+prompt+"\n\n"+indent(body), pad()+S.Muted.Render(hint), m.h)
}

// pick shows a plain menu and returns the chosen row.
// pickIndex is pick that returns the position of the choice, starting on cursor.
func pickIndex(title string, choices []string, cursor int) (int, error) {
	rows := make([]listRow, len(choices))
	for i, c := range choices {
		rows[i] = listRow{Label: c}
	}
	res, err := selectRow(listOpts{Title: title, Rows: rows, Cursor: cursor, NoFilter: true})
	if err != nil {
		return 0, err
	}
	if res.Index < 0 {
		return 0, errBack
	}
	return res.Index, nil
}

func pick(title string, choices []string, current string) (string, error) {
	rows := make([]listRow, len(choices))
	cursor := 0
	for i, c := range choices {
		rows[i] = listRow{Label: c}
		if c == current {
			cursor = i
		}
	}
	res, err := selectRow(listOpts{Title: title, Rows: rows, Cursor: cursor, NoFilter: true})
	if err != nil {
		return "", err
	}
	if res.Index < 0 {
		return "", errBack
	}
	return choices[res.Index], nil
}

// ---------------------------------------------------------------- prompt

type (
	suggestTick struct{ seq int }
	suggestMsg  struct {
		seq   int
		items []string
	}
)

type promptModel struct {
	title     string
	input     textinput.Model
	sugg      []string
	cursor    int // 0 is the text as typed
	seq       int
	w, h      int
	err       error
	accepted  bool
	result    string
	lastQuery string
	plain     bool   // a line of text to edit, with no search suggestions
	hint      string // what to type, shown under the box in plain mode
}

// promptQuery asks for a line of text and lists YouTube's search suggestions
// as you type. Enter takes the highlighted row; the first row is always the
// text as typed.
func promptQuery(title, initial string) (string, error) {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(initial)
	in.CursorEnd()
	in.Cursor.Style = S.Accent
	in.TextStyle = S.Text
	in.Focus()
	out, err := run(&promptModel{title: title, input: in})
	if err != nil {
		return "", err
	}
	m := out.(*promptModel)
	if m.err != nil {
		return "", m.err
	}
	return m.result, nil
}

// promptText asks for a line of text, starting from initial; hint says what to
// type. Esc leaves it as it was (errBack).
func promptText(title, initial, hint string) (string, error) {
	in := textinput.New()
	in.Prompt = ""
	in.SetValue(initial)
	in.CursorEnd()
	in.Cursor.Style = S.Accent
	in.TextStyle = S.Text
	in.Focus()
	out, err := run(&promptModel{title: title, input: in, plain: true, hint: hint})
	if err != nil {
		return "", err
	}
	m := out.(*promptModel)
	if m.err != nil {
		return "", m.err
	}
	return m.result, nil
}

func (m *promptModel) Init() tea.Cmd {
	if m.input.Value() != "" && !m.plain {
		return tea.Batch(textinput.Blink, m.fetch(m.input.Value()))
	}
	return textinput.Blink
}

func (m *promptModel) fetch(q string) tea.Cmd {
	if m.plain {
		return nil
	}
	m.seq++
	seq := m.seq
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return suggestTick{seq} })
}

func (m *promptModel) rows() []string {
	typed := strings.TrimSpace(m.input.Value())
	if typed == "" {
		return nil
	}
	rows := []string{typed}
	for _, s := range m.sugg {
		if s = cleanField(s); s != "" && s != typed {
			rows = append(rows, s)
		}
	}
	return rows
}

func (m *promptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case suggestTick:
		if msg.seq != m.seq {
			return m, nil
		}
		q := strings.TrimSpace(m.input.Value())
		seq := msg.seq
		return m, func() tea.Msg {
			items, _ := services.Suggestions(q)
			return suggestMsg{seq, items}
		}
	case suggestMsg:
		if msg.seq == m.seq {
			m.sugg = msg.items
		}
	case tea.KeyMsg:
		rows := m.rows()
		switch msg.String() {
		case "ctrl+c":
			m.err = errQuit
			return m, tea.Quit
		case "esc":
			m.err = errBack
			return m, tea.Quit
		case "enter":
			if len(rows) > 0 {
				m.result = rows[min(m.cursor, len(rows)-1)]
			}
			return m, tea.Quit
		case "down", "ctrl+n":
			m.cursor = min(m.cursor+1, max(0, len(rows)-1))
			return m, nil
		case "up", "ctrl+p":
			m.cursor = max(0, m.cursor-1)
			return m, nil
		case "tab":
			if len(rows) > 0 {
				m.input.SetValue(rows[min(m.cursor, len(rows)-1)])
				m.input.CursorEnd()
				m.cursor = 0
				return m, m.fetch(m.input.Value())
			}
			return m, nil
		}
		before := m.input.Value()
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.input.Value() != before {
			m.cursor = 0 // the old suggestions stay until the new ones arrive
			return m, tea.Batch(cmd, m.fetch(m.input.Value()))
		}
		return m, cmd
	}
	return m, nil
}

func (m *promptModel) View() string {
	if m.w == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n" + pad() + S.Accent.Render(m.title+" > ") + m.input.View() + "\n\n")
	if m.plain {
		if m.hint != "" {
			b.WriteString(pad() + S.Muted.Render(m.hint) + "\n")
		}
		return withFooter(strings.TrimRight(b.String(), "\n"), pad()+S.Muted.Render("enter save  ·  esc back"), m.h)
	}
	for i, r := range m.rows() {
		if i >= max(1, m.h-6) {
			break
		}
		if i == m.cursor {
			b.WriteString(pad() + S.Accent.Render("▌ ") + clip(S.Bold.Render(r), m.w-margin*2-2) + "\n")
		} else {
			b.WriteString(pad() + "  " + clip(S.Text.Render(r), m.w-margin*2-2) + "\n")
		}
	}
	return withFooter(strings.TrimRight(b.String(), "\n"), pad()+S.Muted.Render("enter search  ·  tab complete  ·  esc back"), m.h)
}

// ---------------------------------------------------------------- dialog

const dialogWidth = 72

type dialogModel struct {
	title string
	style lipgloss.Style
	body  string
	w, h  int
	quit  bool
}

// dialog shows body on its own screen until Enter or Esc. It returns errQuit
// on Ctrl+C and nil otherwise.
func dialog(title string, style lipgloss.Style, body string) error {
	out, err := run(&dialogModel{title: title, style: style, body: body})
	if err != nil {
		// The terminal itself is broken, so plain stderr is all that is left.
		fmt.Printf("%s: %s\n", title, body)
		return nil
	}
	if out.(*dialogModel).quit {
		return errQuit
	}
	return nil
}

func (m *dialogModel) Init() tea.Cmd { return nil }

func (m *dialogModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.quit = true
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m *dialogModel) View() string {
	width := min(dialogWidth, max(20, m.w-margin*2))
	return withFooter("\n"+pad()+S.Accent.Render(m.title)+"\n\n"+indent(m.style.Width(width).Render(m.body)), pad()+S.Muted.Render("enter continue"), m.h)
}

// ---------------------------------------------------------------- progress

// progress reports how far work has got.
type progress func(label string, current, total int)

type (
	progressMsg struct {
		label          string
		current, total int
	}
	progressDone struct{}
)

type progressModel struct {
	heading        string
	label          string
	current, total int
	spin           spinner.Model
	ticks          int
	w              int
	err            error
}

// withProgress runs work on its own screen with a progress bar.
func withProgress(heading string, work func(report progress) error) error {
	sp := spinner.New(spinner.WithSpinner(spinner.Line), spinner.WithStyle(S.Accent))
	m := &progressModel{heading: heading, label: "Working", spin: sp}
	p := tea.NewProgram(m, tea.WithAltScreen())
	var workErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer p.Send(progressDone{})
		workErr = work(func(label string, current, total int) { p.Send(progressMsg{label, current, total}) })
	}()
	if _, err := p.Run(); err != nil {
		return err
	}
	if m.err != nil {
		return m.err
	}
	wg.Wait()
	return workErr
}

func (m *progressModel) Init() tea.Cmd { return m.spin.Tick }

func (m *progressModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w = msg.Width
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		m.ticks++
		return m, cmd
	case progressMsg:
		m.label, m.current, m.total = msg.label, msg.current, msg.total
	case progressDone:
		return m, tea.Quit
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.err = errQuit
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *progressModel) View() string {
	width := max(10, min(50, m.w-margin*2-8))
	head := S.Accent.Render(clip(cleanField(m.heading), max(10, m.w-margin*2)))
	if m.total <= 0 {
		return "\n" + pad() + head + "\n\n" + pad() + m.spin.View() + " " + S.Muted.Render(m.label)
	}
	line := bar(width, float64(m.current)/float64(m.total)) + S.Bold.Render(fmt.Sprintf("  %3d%%", m.current*100/m.total))
	return "\n" + pad() + head + "\n\n" + pad() + line + "\n\n" + pad() + S.Muted.Render(m.label)
}

// pickBanner is pick under the big GOPHERTUBE banner, for the main menu.
func pickBanner(title string, choices []string) (string, error) {
	rows := make([]listRow, len(choices))
	for i, c := range choices {
		rows[i] = listRow{Label: c}
	}
	res, err := selectRow(listOpts{Title: title, Rows: rows, NoFilter: true, Banner: true})
	if err != nil {
		return "", err
	}
	if res.Index < 0 {
		return "", errBack
	}
	return choices[res.Index], nil
}
