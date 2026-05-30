package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	activeStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("228")).
			Background(lipgloss.Color("57")).
			Bold(true)

	inactiveStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241"))

	titleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("228")).
			Background(lipgloss.Color("57")).
			Bold(true).
			Padding(0, 1)

	dirStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("228"))

	fileStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("252"))

	sizeStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241"))

	statusOK = lipgloss.NewStyle().
			Foreground(lipgloss.Color("46"))

	statusErr = lipgloss.NewStyle().
			Foreground(lipgloss.Color("196"))

	helpStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241"))
)

type FileEntry struct {
	Name  string
	Size  int64
	IsDir bool
}

type Panel struct {
	path   string
	files  []FileEntry
	cursor int
}

type model struct {
	left        Panel
	right       Panel
	activeLeft  bool
	status      string
	clipboard   string
	showHidden  bool
	width       int
	height      int
	confirming  bool
	confirmYes  bool
	confirmMsg  string
	inputMode   string
	inputBuf    string
	inputLabel  string
	renameOld   string
}

func listDir(path string, showHidden bool) ([]FileEntry, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	var files []FileEntry
	for _, e := range entries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, FileEntry{
			Name:  name,
			Size:  info.Size(),
			IsDir: e.IsDir(),
		})
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].IsDir != files[j].IsDir {
			return files[i].IsDir
		}
		return strings.ToLower(files[i].Name) < strings.ToLower(files[j].Name)
	})

	return files, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	if info, err := os.Stat(src); err == nil {
		os.Chmod(dst, info.Mode())
	}
	return nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		if err := copyFile(src, dst); err != nil {
			return err
		}
		return os.Remove(src)
	}
	return nil
}

func deleteEntry(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}

func formatSize(size int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)
	switch {
	case size >= GB:
		return fmt.Sprintf("%.1fGB", float64(size)/float64(GB))
	case size >= MB:
		return fmt.Sprintf("%.1fMB", float64(size)/float64(MB))
	case size >= KB:
		return fmt.Sprintf("%.1fKB", float64(size)/float64(KB))
	default:
		return fmt.Sprintf("%dB", size)
	}
}

func (p *Panel) refresh() {
	files, err := listDir(p.path, true)
	if err != nil {
		p.files = nil
		return
	}
	p.files = files
	if p.cursor >= len(p.files) {
		p.cursor = len(p.files) - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
}

func initialModel() model {
	leftPath, _ := filepath.Abs(".")
	rightPath, _ := filepath.Abs(".")

	m := model{
		left:       Panel{path: leftPath},
		right:      Panel{path: rightPath},
		activeLeft: true,
		showHidden: true,
		status:     "Ready",
	}
	m.left.refresh()
	m.right.refresh()
	return m
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		if m.confirming {
			return m.handleConfirm(msg)
		}
		if m.inputMode != "" {
			return m.handleInput(msg)
		}
		return m.handleKey(msg)
	}
	return m, nil
}

func (m model) handleKey(msg tea.KeyMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q", "f10":
		return m, tea.Quit

	case "tab":
		m.activeLeft = !m.activeLeft

	case "up", "k":
		p := m.active()
		if p.cursor > 0 {
			p.cursor--
		}

	case "down", "j":
		p := m.active()
		if p.cursor < len(p.files)-1 {
			p.cursor++
		}

	case "enter":
		p := m.active()
		if len(p.files) == 0 {
			return m, nil
		}
		f := p.files[p.cursor]
		if f.IsDir {
			p.path = filepath.Join(p.path, f.Name)
			p.refresh()
		}

	case "backspace", "ctrl+h":
		p := m.active()
		parent := filepath.Dir(p.path)
		if parent != p.path {
			p.path = parent
			p.refresh()
		}

	case "f2":
		return m.handleCopy()

	case "f3":
		return m.handleMove()

	case "f4":
		return m.handleRename()

	case "f5":
		return m.startDeleteConfirm()

	case "f7":
		return m.startInput("mkdir", "New directory: ")

	case "h":
		m.showHidden = !m.showHidden
		m.left.refresh()
		m.right.refresh()
		m.status = fmt.Sprintf("Hidden files: %v", m.showHidden)
	}

	return m, nil
}

func (m *model) active() *Panel {
	if m.activeLeft {
		return &m.left
	}
	return &m.right
}

func (m *model) other() *Panel {
	if m.activeLeft {
		return &m.right
	}
	return &m.left
}

func (m model) handleCopy() (model, tea.Cmd) {
	p := m.active()
	if len(p.files) == 0 {
		m.status = "No file selected"
		return m, nil
	}
	f := p.files[p.cursor]
	src := filepath.Join(p.path, f.Name)

	if m.clipboard == "" {
		m.clipboard = src
		m.status = fmt.Sprintf("Copied: %s (navigate to target, F2 to paste)", f.Name)
		return m, nil
	}

	dst := filepath.Join(p.path, filepath.Base(m.clipboard))
	if err := copyFile(m.clipboard, dst); err != nil {
		m.status = statusErr.Render(fmt.Sprintf("Copy error: %v", err))
	} else {
		m.status = statusOK.Render(fmt.Sprintf("Copied to: %s", dst))
	}
	m.clipboard = ""
	p.refresh()
	m.other().refresh()
	return m, nil
}

func (m model) handleMove() (model, tea.Cmd) {
	p := m.active()
	if len(p.files) == 0 {
		m.status = "No file selected"
		return m, nil
	}
	f := p.files[p.cursor]
	src := filepath.Join(p.path, f.Name)

	if m.clipboard == "" {
		m.clipboard = src
		m.status = fmt.Sprintf("Move: %s (navigate to target, F3 to paste)", f.Name)
		return m, nil
	}

	dst := filepath.Join(p.path, filepath.Base(m.clipboard))
	if err := moveFile(m.clipboard, dst); err != nil {
		m.status = statusErr.Render(fmt.Sprintf("Move error: %v", err))
	} else {
		m.status = statusOK.Render(fmt.Sprintf("Moved to: %s", dst))
	}
	m.clipboard = ""
	p.refresh()
	m.other().refresh()
	return m, nil
}

func (m model) startDeleteConfirm() (model, tea.Cmd) {
	p := m.active()
	if len(p.files) == 0 {
		m.status = "No file selected"
		return m, nil
	}
	f := p.files[p.cursor]
	m.confirming = true
	m.confirmYes = false
	m.confirmMsg = fmt.Sprintf("Delete '%s'? (y/n)", f.Name)
	return m, nil
}

func (m model) handleConfirm(msg tea.KeyMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y":
		m.confirming = false
		p := m.active()
		f := p.files[p.cursor]
		path := filepath.Join(p.path, f.Name)
		if err := deleteEntry(path); err != nil {
			m.status = statusErr.Render(fmt.Sprintf("Delete error: %v", err))
		} else {
			m.status = statusOK.Render(fmt.Sprintf("Deleted: %s", f.Name))
		}
		p.refresh()
		return m, nil
	case "n", "N", "esc":
		m.confirming = false
		m.status = "Delete cancelled"
		return m, nil
	}
	return m, nil
}

func (m model) startInput(mode, label string) (model, tea.Cmd) {
	m.inputMode = mode
	m.inputBuf = ""
	m.inputLabel = label
	return m, nil
}

func (m model) handleInput(msg tea.KeyMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.inputMode = ""
		m.inputBuf = ""
		m.status = "Cancelled"
		return m, nil

	case "enter":
		p := m.active()
		val := m.inputBuf
		m.inputMode = ""
		m.inputBuf = ""

		if val == "" {
			m.status = "Empty input"
			return m, nil
		}

		switch m.inputMode {
		case "mkdir":
			path := filepath.Join(p.path, val)
			if err := os.MkdirAll(path, 0755); err != nil {
				m.status = statusErr.Render(fmt.Sprintf("Mkdir error: %v", err))
			} else {
				m.status = statusOK.Render(fmt.Sprintf("Created: %s", val))
			}
		case "rename":
			if err := os.Rename(m.renameOld, filepath.Join(p.path, val)); err != nil {
				m.status = statusErr.Render(fmt.Sprintf("Rename error: %v", err))
			} else {
				m.status = statusOK.Render(fmt.Sprintf("Renamed to: %s", val))
			}
		}
		p.refresh()
		m.other().refresh()
		return m, nil

	case "backspace":
		if len(m.inputBuf) > 0 {
			m.inputBuf = m.inputBuf[:len(m.inputBuf)-1]
		}

	default:
		if len(msg.String()) == 1 {
			m.inputBuf += msg.String()
		}
	}
	return m, nil
}

func (m model) handleRename() (model, tea.Cmd) {
	p := m.active()
	if len(p.files) == 0 {
		m.status = "No file selected"
		return m, nil
	}
	f := p.files[p.cursor]
	m.inputMode = "rename"
	m.inputBuf = f.Name
	m.inputLabel = "Rename to: "
	m.renameOld = filepath.Join(p.path, f.Name)
	return m, nil
}

func (m model) renderPanel(p *Panel, active bool) string {
	h := m.height - 4
	if h < 1 {
		h = 1
	}

	var rows []string

	title := titleStyle.Render(p.path)
	rows = append(rows, title)
	rows = append(rows, "")

	header := inactiveStyle.Render("  Name") + "          " + inactiveStyle.Render("Size")
	rows = append(rows, header)

	if len(p.files) == 0 {
		rows = append(rows, inactiveStyle.Render("  (empty)"))
	} else {
		start := 0
		end := len(p.files)
		if end > h-3 {
			end = h - 3
		}

		for i := start; i < end; i++ {
			f := p.files[i]
			name := "  "
			if f.IsDir {
				name += dirStyle.Render(f.Name + "/")
			} else {
				name += fileStyle.Render(f.Name)
			}

			size := ""
			if !f.IsDir {
				size = sizeStyle.Render(formatSize(f.Size))
			}

			row := fmt.Sprintf("%-40s %10s", name, size)
			if i == p.cursor {
				if active {
					row = activeStyle.Render(row)
				} else {
					row = lipgloss.NewStyle().
						Foreground(lipgloss.Color("228")).
						Background(lipgloss.Color("237")).
						Render(row)
				}
			}
			rows = append(rows, row)
		}
	}

	return strings.Join(rows, "\n")
}

func (m model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Loading..."
	}

	panelWidth := (m.width - 1) / 2

	leftView := m.renderPanel(&m.left, m.activeLeft)
	rightView := m.renderPanel(&m.right, !m.activeLeft)

	leftLines := strings.Split(leftView, "\n")
	rightLines := strings.Split(rightView, "\n")

	maxLines := len(leftLines)
	if len(rightLines) > maxLines {
		maxLines = len(rightLines)
	}

	panels := ""
	for i := 0; i < maxLines; i++ {
		l := ""
		r := ""
		if i < len(leftLines) {
			l = leftLines[i]
		}
		if i < len(rightLines) {
			r = rightLines[i]
		}
		panels += lipgloss.JoinHorizontal(lipgloss.Top,
			lipgloss.NewStyle().Width(panelWidth).Render(l),
			lipgloss.NewStyle().Width(panelWidth).Render(r),
		) + "\n"
	}

	help := helpStyle.Render("Tab:Switch  Enter:Open  F2:Copy  F3:Move  F4:Rename  F5:Del  F7:Mkdir  h:Hidden  q:Quit")
	status := m.status

	var inputLine string
	if m.inputMode != "" {
		inputLine = fmt.Sprintf("\n%s %s_", m.inputLabel, m.inputBuf)
	}

	var confirmLine string
	if m.confirming {
		confirmLine = fmt.Sprintf("\n%s", m.confirmMsg)
	}

	return panels + "\n" + status + "\n" + help + inputLine + confirmLine
}

func main() {
	p := tea.NewProgram(initialModel(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
