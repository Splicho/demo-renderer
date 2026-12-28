package main

import (
	"bufio"
	"context"

	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type Config struct {
	DemoFolder    string `json:"demo_folder"`
	WolfcamFolder string `json:"wolfcam_folder"`
	FFmpegDir     string `json:"ffmpeg_dir"`
	Scanner       string `json:"scanner"`
	Cutter        string `json:"cutter"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	FPS           int    `json:"fps"`
	CRF           int    `json:"crf"`
}
type Candidate struct {
	Rank           int
	Demo, Category string
	Kills          int
	Weapon         string
	Start, End     float64
	Victim, POV    string
	ID             string
	Game, Evidence string
	Score          int
}
type State struct {
	Done map[string]string `json:"done"`
}

var cfg Config
var root string
var stdin = bufio.NewReader(os.Stdin)
var stopCtx context.Context

const reset = "\x1b[0m"
const cyan = "\x1b[96m"
const green = "\x1b[92m"
const yellow = "\x1b[93m"
const red = "\x1b[91m"
const dim = "\x1b[90m"

var (
	uiTitleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#65F0D0"))
	uiSubtitleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#9AA6B2"))
	uiPanelStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#38566B")).Padding(1, 2)
	uiSelectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#101820")).Background(lipgloss.Color("#65F0D0")).Padding(0, 1)
	uiNormalStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#E3E9EF")).Padding(0, 1)
	uiHelpStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#8795A1"))
	uiDetailStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#A9BBC5"))
)

type menuItem struct{ title, detail string }
type menuModel struct {
	cursor, width, height int
	choice                string
}

var menuItems = []menuItem{
	{"Scan demos", "Rank highlights by shot difficulty, movement and kill pace."},
	{"Render clips", "Choose a preset, color or color + depth, and batch size."},
	{"Queue and render status", "Review candidate count and completed render progress."},
	{"Open folders", "Open the candidate, rendered, and log folders."},
	{"Edit settings", "Update Quake Live, WolfcamQL, and FFmpeg paths."},
	{"Exit", "Close Demo Renderer."},
}

func (m menuModel) Init() tea.Cmd { return nil }
func (m menuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			m.cursor = (m.cursor + len(menuItems) - 1) % len(menuItems)
		case "down", "j":
			m.cursor = (m.cursor + 1) % len(menuItems)
		case "1", "2", "3", "4", "5":
			m.choice = msg.String()
			if m.choice == "q" {
				return m, tea.Quit
			}
			m.cursor = int(m.choice[0] - '1')
			return m, tea.Quit
		case "enter":
			if m.cursor == len(menuItems)-1 {
				m.choice = "q"
			} else {
				m.choice = strconv.Itoa(m.cursor + 1)
			}
			return m, tea.Quit
		case "q", "esc", "ctrl+c":
			m.choice = "q"
			return m, tea.Quit
		}
	}
	return m, nil
}
func (m menuModel) View() string {
	if m.width < 1 {
		m.width = 80
	}
	if m.height < 1 {
		m.height = 24
	}
	frameWidth := min(70, max(34, m.width-10))
	innerWidth := frameWidth - 4
	title := lipgloss.JoinHorizontal(lipgloss.Center,
		uiTitleStyle.Render("DEMO RENDERER"),
		uiSubtitleStyle.Render("   /   QUAKE LIVE CLIP WORKFLOW"),
	)
	rows := make([]string, 0, len(menuItems))
	for i, item := range menuItems {
		prefix := "  "
		style := uiNormalStyle
		if i == m.cursor {
			prefix = "› "
			style = uiSelectedStyle
		}
		text := fmt.Sprintf("%s%d   %s", prefix, i+1, item.title)
		rows = append(rows, style.Width(innerWidth-2).Render(text))
	}
	detail := uiDetailStyle.Width(innerWidth).Render(menuItems[m.cursor].detail)
	panelContent := strings.Join(append(rows, "", detail), "\n")
	panel := uiPanelStyle.Width(frameWidth).Render(panelContent)
	help := uiHelpStyle.Render("↑/↓ or j/k move   •   enter select   •   q quit")
	content := lipgloss.JoinVertical(lipgloss.Center, title, "", panel, "", help)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}
func runMenu() (string, error) {
	program := tea.NewProgram(menuModel{width: 80, height: 24}, tea.WithAltScreen())
	result, err := program.Run()
	if err != nil {
		return "", err
	}
	return result.(menuModel).choice, nil
}

func main() {

	exe, _ := os.Executable()
	root = filepath.Dir(exe)
	if _, e := os.Stat(filepath.Join(root, "config.json")); e != nil {
		if wd, x := os.Getwd(); x == nil {
			root = wd
		}
	}
	if e := loadConfig(); e != nil {
		fmt.Println(red + e.Error() + reset)
		pause()
		return
	}
	for _, d := range []string{"candidate_demos", "rendered", "logs"} {
		_ = os.MkdirAll(filepath.Join(root, d), 0755)
	}
	for {
		s, err := runMenu()
		if err != nil {
			fmt.Println(red + "Terminal UI failed: " + err.Error() + reset)
			pause()
			return
		}
		switch strings.ToLower(s) {
		case "1":
			scan()
		case "2":
			render()
		case "3":
			status()
		case "4":
			openFolders()
		case "5":
			editSettings()
		case "q", "":
			return
		}
		pause()
	}
}
func progressBar(done, total, width int) string {
	if total < 1 {
		total = 1
	}
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	bar := newProgressBar(width)
	return bar.ViewAs(float64(done) / float64(total))
}
func newProgressBar(width int) progress.Model {
	bar := progress.New(
		progress.WithWidth(width),
		progress.WithGradient("#168F91", "#65F0D0"),
		progress.WithoutPercentage(),
		progress.WithFillCharacters('█', '░'),
	)
	bar.EmptyColor = "#28414D"
	return bar
}
func movingBar(pos, width, segment int) string {
	if width < 1 {
		return "[]"
	}
	if segment > width {
		segment = width
	}
	start := pos % (width - segment + 1)
	return "[" + dim + strings.Repeat("-", start) + cyan + strings.Repeat("#", segment) + dim + strings.Repeat("-", width-start-segment) + reset + "]"
}
func renderKey(c Candidate) string {
	if c.ID != "" {
		return fmt.Sprintf("%s@%dx%d@%dfps", c.ID, cfg.Width, cfg.Height, cfg.FPS)
	}
	rank := c.Rank
	if cfg.Width == 2560 && cfg.Height == 1440 && cfg.FPS == 60 {
		return strconv.Itoa(rank) // Keep compatibility with the original 1440p60 checkpoint.
	}
	return fmt.Sprintf("%d@%dx%d@%dfps", rank, cfg.Width, cfg.Height, cfg.FPS)
}
func layerKey(c Candidate, depth bool) string {
	key := renderKey(c)
	if depth {
		return key + "@depth"
	}
	return key
}
func depthFile(color string) string { return strings.TrimSuffix(color, ".mp4") + "-depth.mp4" }
func complete(s State, c Candidate, depth bool) bool {
	output := s.Done[layerKey(c, depth)]
	if output == "" {
		return false
	}
	if !depth {
		return true
	}
	for _, file := range []string{output, depthFile(output)} {
		if info, err := os.Stat(file); err != nil || info.Size() == 0 {
			return false
		}
	}
	return true
}
func probeTool() (string, error) {
	path := "ffprobe.exe"
	if cfg.FFmpegDir != "" {
		path = filepath.Join(cfg.FFmpegDir, path)
	}
	return exec.LookPath(path)
}
func renderOutputDir(depth bool) string {
	dir := filepath.Join(root, "rendered")
	if cfg.Width != 2560 || cfg.Height != 1440 || cfg.FPS != 60 {
		dir = filepath.Join(dir, fmt.Sprintf("%dx%d_%dfps", cfg.Width, cfg.Height, cfg.FPS))
	}
	if depth {
		dir = filepath.Join(dir, "with-depth")
	}
	_ = os.MkdirAll(dir, 0755)
	return dir
}
func chooseBatchSize(remaining int) int {
	if remaining < 1 {
		return 0
	}
	fmt.Printf("\nHow many clips this run? (remaining: %d)\n", remaining)
	fmt.Println("  1  20 clips    2  50 clips    3  100 clips    4  All remaining    5  Custom")
	fmt.Print("Choice [1]: ")
	switch strings.ToLower(read()) {
	case "", "1":
		return min(20, remaining)
	case "2":
		return min(50, remaining)
	case "3":
		return min(100, remaining)
	case "4", "a", "all":
		return remaining
	case "5", "c", "custom":
		for {
			fmt.Printf("Enter clip count (1-%d): ", remaining)
			n, err := strconv.Atoi(read())
			if err == nil && n > 0 {
				return min(n, remaining)
			}
			fmt.Println(yellow + "Enter a positive number." + reset)
		}
	default:
		fmt.Println(yellow + "Unknown choice; using 20 clips." + reset)
		return min(20, remaining)
	}
}
func chooseRenderPreset() bool {
	fmt.Printf("\nRender preset (current: %dp %dfps)\n", cfg.Height, cfg.FPS)
	fmt.Println("  1  1080p 30 fps       2  1080p 60 fps")
	fmt.Println("  3  1440p / 2K 30 fps  4  1440p / 2K 60 fps")
	fmt.Println("  5  4K UHD 30 fps      6  4K UHD 60 fps")
	fmt.Println("  7  Custom width, height, and frame rate")
	fmt.Print("Choice [Enter keeps current]: ")
	switch strings.ToLower(read()) {
	case "", "current":
		return true
	case "1":
		cfg.Width, cfg.Height, cfg.FPS = 1920, 1080, 30
	case "2":
		cfg.Width, cfg.Height, cfg.FPS = 1920, 1080, 60
	case "3":
		cfg.Width, cfg.Height, cfg.FPS = 2560, 1440, 30
	case "4":
		cfg.Width, cfg.Height, cfg.FPS = 2560, 1440, 60
	case "5":
		cfg.Width, cfg.Height, cfg.FPS = 3840, 2160, 30
	case "6":
		cfg.Width, cfg.Height, cfg.FPS = 3840, 2160, 60
	case "7", "c", "custom":
		var w, h, fps int
		fmt.Print("Width (320-7680): ")
		if _, err := fmt.Sscan(read(), &w); err != nil {
			fmt.Println(red + "Invalid width." + reset)
			return false
		}
		fmt.Print("Height (240-4320): ")
		if _, err := fmt.Sscan(read(), &h); err != nil {
			fmt.Println(red + "Invalid height." + reset)
			return false
		}
		fmt.Print("Frame rate (1-240): ")
		if _, err := fmt.Sscan(read(), &fps); err != nil {
			fmt.Println(red + "Invalid frame rate." + reset)
			return false
		}
		if w < 320 || w > 7680 || h < 240 || h > 4320 || fps < 1 || fps > 240 {
			fmt.Println(red + "Custom values are outside the allowed ranges." + reset)
			return false
		}
		cfg.Width, cfg.Height, cfg.FPS = w, h, fps
	default:
		fmt.Println(yellow + "Unknown choice; keeping current preset." + reset)
	}
	return true
}
func read() string { s, _ := stdin.ReadString('\n'); return strings.TrimSpace(s) }
func pause()       { fmt.Print("\nPress Enter to return to menu..."); read() }
func loadConfig() error {
	path := filepath.Join(root, "config.json")
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		cfg = Config{DemoFolder: `C:\Program Files (x86)\Steam\steamapps\common\Quake Live\baseq3\demos`, WolfcamFolder: `E:\Wolf Whisperer\WolfcamQL`, FFmpegDir: "", Scanner: `tools\frag_scan.exe`, Cutter: `tools\UDT_cutter.exe`, Width: 2560, Height: 1440, FPS: 60, CRF: 18}
		return saveConfig()
	}
	if e != nil {
		return e
	}
	return json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &cfg)
}
func saveConfig() error {
	b, e := json.MarshalIndent(cfg, "", "  ")
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(root, "config.json"), append(b, '\n'), 0644)
}
func queuePath() string { return filepath.Join(root, "candidate_queue.csv") }
func statePath() string { return filepath.Join(root, "state.json") }
func loadQueue() ([]Candidate, error) {
	f, e := os.Open(queuePath())
	if e != nil {
		return nil, e
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, e := r.ReadAll()
	if e != nil {
		return nil, e
	}
	if len(rows) < 1 {
		return nil, nil
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		idx[strings.TrimPrefix(h, "\ufeff")] = i
	}
	at := func(row []string, k string) string {
		if i, ok := idx[k]; ok && i < len(row) {
			return row[i]
		}
		return ""
	}
	out := make([]Candidate, 0, len(rows)-1)
	for _, row := range rows[1:] {
		n, _ := strconv.Atoi(at(row, "Rank"))
		k, _ := strconv.Atoi(at(row, "Kills"))
		a, _ := strconv.ParseFloat(at(row, "ReviewStartSeconds"), 64)
		b, _ := strconv.ParseFloat(at(row, "ReviewEndSeconds"), 64)
		score, _ := strconv.Atoi(at(row, "Score"))
		out = append(out, Candidate{n, at(row, "Demo"), at(row, "Category"), k, at(row, "Weapons"), a, b, at(row, "VictimClient"), at(row, "POVClient"), at(row, "ClipID"), at(row, "GameState"), at(row, "Evidence"), score})
	}
	return out, nil
}

type scanProgressMsg struct{ done, total int }
type scanFinishedMsg struct{}
type scanResult struct {
	err      error
	warnings []string
}
type scanProgressModel struct {
	bar           progress.Model
	done, total   int
	width, height int
	cancel        context.CancelFunc
	canceled      bool
}

func (m scanProgressModel) Init() tea.Cmd { return nil }
func (m scanProgressModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case scanProgressMsg:
		m.done, m.total = msg.done, msg.total
	case scanFinishedMsg:
		return m, tea.Quit
	case tea.KeyMsg:
		if msg.String() == "q" || msg.String() == "esc" || msg.String() == "ctrl+c" {
			m.canceled = true
			m.cancel()
			return m, tea.Quit
		}
	}
	return m, nil
}
func (m scanProgressModel) View() string {
	if m.width < 1 {
		m.width = 80
	}
	if m.height < 1 {
		m.height = 24
	}
	pct := 0
	fraction := 0.0
	status := "Reading demo files..."
	if m.total > 0 {
		fraction = float64(m.done) / float64(m.total)
		pct = int(fraction * 100)
		status = fmt.Sprintf("%s / %s demos", formatCount(m.done), formatCount(m.total))
	}
	bar := m.bar.ViewAs(fraction)
	content := lipgloss.JoinVertical(lipgloss.Left,
		uiTitleStyle.Render("SCANNING DEMOS"),
		uiDetailStyle.Render("Finding the selected Quake Live frag patterns"),
		"",
		bar,
		uiSubtitleStyle.Render(fmt.Sprintf("%3d%%   %s", pct, status)),
		"",
		uiHelpStyle.Render("q or Esc cancels the scan"),
	)
	panel := uiPanelStyle.Width(58).Render(content)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, panel)
}
func formatCount(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func scan() {
	mode := quality{w: 80, h: 24}
	mode.preset(0)
	selectedMode, uiError := tea.NewProgram(mode, tea.WithAltScreen()).Run()
	if uiError != nil {
		fmt.Println(uiError)
		return
	}
	mode = selectedMode.(quality)
	if !mode.ok {
		return
	}
	initial := picker{width: 80, height: 24, kills: 3, accuracy: 50}
	for i, f := range filters {
		switch f.key {
		case "FRAG_RUN", "CLUTCH", "LG_ACCURACY", "LG_PIN", "MID_AIR", "FLICK_RAIL", "MULTI_FRAG_RAIL", "LG_DODGE", "SNAP_RAIL", "AIR_DIRECT", "DIRECT_STREAK", "WEAPON_COMBO", "LOW_HP":
			initial.checked[i] = true
		}
	}
	resultModel, err := tea.NewProgram(initial, tea.WithAltScreen()).Run()
	if err != nil {
		fmt.Println(err)
		return
	}
	choices := resultModel.(picker)
	if !choices.confirmed {
		return
	}
	selected := map[string]bool{}
	var keys []string
	for i, f := range filters {
		if choices.checked[i] {
			keys = append(keys, f.key)
			selected[f.key] = true
		}
	}
	scanner := filepath.Join(root, cfg.Scanner)
	if _, e := os.Stat(scanner); e != nil {
		fmt.Println(red + "Scanner missing: " + scanner + reset)
		return
	}
	raw := filepath.Join(root, "scan_events.csv")
	scanCtx, cancelScan := context.WithCancel(context.Background())
	defer cancelScan()
	cmd := exec.CommandContext(scanCtx, scanner, cfg.DemoFolder, raw, strings.Join(append(keys, "SCOUT"), ","), strconv.Itoa(choices.kills), strconv.Itoa(choices.accuracy))
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if e := cmd.Start(); e != nil {
		fmt.Println(red + e.Error() + reset)
		return
	}
	go io.Copy(io.Discard, stdout)
	program := tea.NewProgram(scanProgressModel{bar: newProgressBar(48), width: 80, height: 24, cancel: cancelScan}, tea.WithAltScreen())
	resultCh := make(chan scanResult, 1)
	go func() {
		warnings := []string{}
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "SCAN_PROGRESS ") {
				fields := strings.Fields(line)
				if len(fields) == 3 {
					done, _ := strconv.Atoi(fields[1])
					total, _ := strconv.Atoi(fields[2])
					program.Send(scanProgressMsg{done: done, total: total})
				}
			} else if strings.Contains(line, "parse warning") {
				warnings = append(warnings, line)
			}
		}
		result := scanResult{err: cmd.Wait(), warnings: warnings}
		resultCh <- result
		program.Send(scanFinishedMsg{})
	}()
	_, uiErr := program.Run()
	if uiErr != nil {
		cancelScan()
	}
	result := <-resultCh
	for _, warning := range result.warnings {
		fmt.Println(yellow + warning + reset)
	}
	if scanCtx.Err() != nil {
		fmt.Println("Scan canceled.")
		return
	}
	if result.err != nil {
		fmt.Println(red + "Scan failed: " + result.err.Error() + reset)
		return
	}
	events, e := readEvents(raw, selected, mode)
	if e != nil {
		fmt.Println(red + e.Error() + reset)
		return
	}
	if len(events) == 0 {
		fmt.Println("No qualifying matches. Previous queue still active. Try a lower threshold.")
		return
	}
	counts := map[string]int{}
	for _, event := range events {
		for _, tag := range strings.Split(event.Category, "+") {
			counts[tag]++
		}
	}
	for _, key := range keys {
		fmt.Printf("%-20s %d\n", key, counts[key])
	}
	if e = writeQueue(events); e != nil {
		fmt.Println(red + e.Error() + reset)
		return
	}
	fmt.Printf("\n%s • %d+ • unverified candidates\n", modes[mode.mode], mode.threshold)
	for i, c := range events[:min(10, len(events))] {
		fmt.Printf("%2d  %3d/100  %s  %.1fs  %s\n    %s\n", i+1, c.Score, filepath.Base(c.Demo), c.Start, c.Category, c.Evidence)
	}
	fmt.Printf(green+"Scan complete: %d candidates saved to candidate_queue.csv\n"+reset, len(events))
}
func readEvents(file string, selected map[string]bool, mode quality) ([]Candidate, error) {
	f, e := os.Open(file)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, e := r.ReadAll()
	if e != nil {
		return nil, e
	}
	if len(rows) < 2 {
		return nil, nil
	}
	h := map[string]int{}
	for i, v := range rows[0] {
		h[strings.TrimPrefix(v, "\ufeff")] = i
	}
	get := func(row []string, k string) string {
		if i, ok := h[k]; ok && i < len(row) {
			return row[i]
		}
		return ""
	}
	if _, ok := h["Metrics"]; !ok {
		return nil, errors.New("Update tools/frag_scan.exe to use quality scanning")
	}
	groups := map[string][]moment{}
	for _, row := range rows[1:] {
		cat := get(row, "Category")
		if !selected[cat] && cat != "POV_KILL" && cat != "RAIL_HIT" && cat != "ROCKET_HIT" {
			continue
		}
		start, _ := strconv.Atoi(get(row, "StartServerTimeMs"))
		end, _ := strconv.Atoi(get(row, "EndServerTimeMs"))
		if end < start {
			continue
		}
		kills, _ := strconv.Atoi(get(row, "Kills"))
		c := Candidate{Demo: get(row, "Demo"), Game: get(row, "GameState"), Category: cat, Kills: kills, Weapon: get(row, "Weapon"), Victim: get(row, "VictimClient"), POV: get(row, "POVClient")}
		key := c.Demo + "|" + c.Game
		m, ok := decodeMetrics(get(row, "Metrics"))
		groups[key] = append(groups[key], moment{c, start, end, m, ok})
	}
	items := []Candidate{}
	for _, g := range groups {
		items = append(items, scoreGroup(g, selected, mode)...)
	}
	return shortlist(items, mode)
}
func writeQueue(items []Candidate) error {
	f, e := os.CreateTemp(root, "queue-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	w := csv.NewWriter(f)
	_ = w.Write([]string{"Rank", "Demo", "Category", "Kills", "Weapons", "ReviewStartSeconds", "ReviewEndSeconds", "VictimClient", "POVClient", "ClipID", "GameState", "Score", "Tier", "Evidence", "PlaybackVerified"})
	for i := range items {
		items[i].Rank = i + 1
		c := items[i]
		killText := ""
		if c.Kills > 0 {
			killText = strconv.Itoa(c.Kills)
		}
		_ = w.Write([]string{strconv.Itoa(c.Rank), c.Demo, c.Category, killText, c.Weapon, fmt.Sprintf("%.3f", c.Start), fmt.Sprintf("%.3f", c.End), c.Victim, c.POV, c.ID, c.Game, strconv.Itoa(c.Score), tier(c.Score), c.Evidence, "false"})
	}
	w.Flush()
	e = w.Error()
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), queuePath())
}
func loadState() State {
	s := State{Done: map[string]string{}}
	b, e := os.ReadFile(statePath())
	if e == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Done == nil {
		s.Done = map[string]string{}
	}
	return s
}
func saveState(s State) error {
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	tmp := statePath() + ".tmp"
	if e = os.WriteFile(tmp, b, 0644); e != nil {
		return e
	}
	return os.Rename(tmp, statePath())
}

func mergeTags(tags, extra string) string {
	for _, tag := range strings.Split(extra, "+") {
		if tag != "" && !strings.Contains("+"+tags+"+", "+"+tag+"+") {
			tags += "+" + tag
		}
	}
	return tags
}

// All single-hit detectors add the same five seconds after impact, but some
// begin at launch or burst start. Match their evidence before comparing cuts.
func uniqueCuts(items []Candidate, s State, depth bool) []Candidate {
	type key struct {
		demo, game, evidence string
		start, end           float64
	}
	for _, byHit := range []bool{true, false} {
		seen := map[key]int{}
		out := make([]Candidate, 0, len(items))
		for _, c := range items {
			k := key{demo: strings.ToLower(filepath.Clean(c.Demo)), game: c.Game, start: c.Start, end: c.End}
			if byHit {
				if c.Evidence == "" || c.Kills > 1 {
					out = append(out, c)
					continue
				}
				k.start = 0
				k.evidence = c.Evidence
			}
			if i, ok := seen[k]; ok {
				a := &out[i]
				tags := mergeTags(a.Category, c.Category)
				score, kills := max(a.Score, c.Score), max(a.Kills, c.Kills)
				// Keep an existing completed ID, even if its lead-in is shorter.
				doneA, doneC := complete(s, *a, depth), complete(s, c, depth)
				if (doneC && !doneA) || (doneA == doneC && c.Start < a.Start) {
					*a = c
				}
				a.Category, a.Score, a.Kills = tags, score, kills
				continue
			}
			seen[k] = len(out)
			out = append(out, c)
		}
		items = out
	}
	return items
}

func render() {
	var stop context.CancelFunc
	stopCtx, stop = signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	items, e := loadQueue()
	if e != nil {
		fmt.Println(yellow + "No queue yet. Choose Scan first." + reset)
		return
	}
	if len(items) == 0 {
		fmt.Println(yellow + "Queue is empty." + reset)
		return
	}
	wolf := filepath.Join(cfg.WolfcamFolder, "wolfcamql.exe")
	if _, e = os.Stat(wolf); e != nil {
		fmt.Println(red + "Wolfcam executable missing: " + wolf + reset)
		return
	}
	cutter := filepath.Join(root, cfg.Cutter)
	if _, e = os.Stat(cutter); e != nil {
		fmt.Println(red + "UDT cutter missing: " + cutter + reset)
		return
	}
	s := loadState()
	if !chooseRenderPreset() {
		return
	}
	fmt.Println("\nRender layers\n  1  Color only (default)\n  2  Color + depth map (two MP4s)")
	fmt.Print("Choice [1]: ")
	depth := false
	switch strings.ToLower(read()) {
	case "", "1", "n", "no":
	case "2", "y", "yes":
		depth = true
		if _, err := probeTool(); err != nil {
			fmt.Println(red + "Depth rendering requires ffprobe alongside FFmpeg." + reset)
			return
		}
	default:
		return
	}
	items = uniqueCuts(items, s, depth)
	outputDir := renderOutputDir(depth)
	done := 0
	for _, c := range items {
		if complete(s, c, depth) {
			done++
		}
	}
	remaining := max(0, len(items)-done)
	if remaining == 0 {
		fmt.Println(green + "All clips have already been rendered with this preset." + reset)
		return
	}
	batchSize := chooseBatchSize(remaining)
	if batchSize < 1 {
		return
	}
	fmt.Printf("\nQueue: %d clips • completed at this preset: %d • this run: %d • output: %s\nPress Ctrl+C to stop; completed clips stay checkpointed. Enter to start: ", len(items), done, batchSize, outputDir)
	read()
	attempted, stalled := 0, 0
	previousStall := false
	unavailable := map[string]bool{}
	missing := 0
	for i, c := range items {
		if attempted >= batchSize {
			break
		}
		if stopCtx.Err() != nil {
			fmt.Println(yellow + "Stopped. Current clip remains pending; rerun Render Clips to resume." + reset)
			return
		}
		key := layerKey(c, depth)
		if complete(s, c, depth) {
			continue
		}
		fmt.Printf("\r%sQueue %s %d/%d clips complete%s\n", cyan, progressBar(done, len(items), 48), done, len(items), reset)
		if unavailable[c.Demo] {
			missing++
			continue
		}
		src := c.Demo
		if !filepath.IsAbs(src) {
			src = filepath.Join(cfg.DemoFolder, src)
			if filepath.Ext(src) == "" {
				src += ".dm_91"
			}
		}
		if _, e = os.Stat(src); e != nil {
			fmt.Printf("\n%sMissing demo: %s%s\n", red, src, reset)
			continue
		}
		slug := safe(filepath.Base(strings.TrimSuffix(src, filepath.Ext(src))))
		name := fmt.Sprintf("%04d_%s", c.Rank, slug)
		if c.ID != "" {
			name = fmt.Sprintf("%s_%s", safe(c.ID), slug)
		}
		out := filepath.Join(outputDir, name+".mp4")
		if info, x := os.Stat(out); !depth && x == nil && info.Size() > 100000 {
			s.Done[key] = out
			done++
			_ = saveState(s)
			continue
		}
		attempted++
		if c.Evidence != "" {
			fmt.Printf("\n%d/100  %s\n", c.Score, c.Evidence)
		}
		fmt.Printf("\n%s[%d/%d] %s • %s • %.1f–%.1fs%s\n", cyan, i+1, len(items), name, c.Category, c.Start, c.End, reset)
		cutDir := filepath.Join(root, "candidate_demos")
		dest := filepath.Join(cutDir, name+".dm_91")
		start, end := int(math.Floor(c.Start)), int(math.Ceil(c.End))
		if end <= start || start < 0 {
			fmt.Println("Invalid clip range")
			return
		}
		if x := runWithLoadingBar("Cutting demo", func() error {
			dir, err := os.MkdirTemp(cutDir, "cut-")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)
			if err = exec.CommandContext(stopCtx, cutter, "t", "-o="+dir, "-s="+strconv.Itoa(start), "-e="+strconv.Itoa(end), src).Run(); err != nil {
				return err
			}
			files, err := filepath.Glob(filepath.Join(dir, "*.dm_91"))
			if err != nil || len(files) != 1 {
				return errors.New("expected one new cut demo")
			}
			return os.Rename(files[0], dest)
		}); x != nil {
			fmt.Println(red + "Cut failed: " + x.Error() + reset)
			logFailure(name, x)
			return
		}
		if x := renderOne(wolf, dest, out, end-start, depth); x != nil {
			if stopCtx.Err() != nil {
				fmt.Println("Stopped. Clip remains pending.")
				return
			}
			logFailure(name, x)
			if errors.Is(x, errMissingMap) {
				unavailable[c.Demo] = true
				missing++
				fmt.Println(yellow + x.Error() + ". Leaving this demo pending and continuing." + reset)
				continue
			}
			if errors.Is(x, errStalled) && !previousStall {
				previousStall = true
				stalled++
				fmt.Println(yellow + "Clip stalled and remains pending. " + x.Error() + reset)
				continue
			}
			fmt.Println(red + "Batch paused. " + x.Error() + reset)
			return
		}
		previousStall = false
		s.Done[key] = out
		done++
		if x := saveState(s); x != nil {
			fmt.Println(red + "Could not save resume state: " + x.Error() + reset)
			return
		}
		fmt.Println(green + "Saved " + out + reset)
		if depth {
			fmt.Println(green + "Depth " + depthFile(out) + reset)
		}
	}
	fmt.Printf("%sQueue %s %d/%d clips complete%s\n", green, progressBar(done, len(items), 48), done, len(items), reset)
	if missing > 0 {
		fmt.Printf("%d clips pending due to missing maps. See logs/render-errors.log.\n", missing)
	}
	if stalled > 0 {
		fmt.Printf("Batch finished with %d stalled clip(s) pending. See logs/render-errors.log.\n", stalled)
		return
	}
	fmt.Println(green + "Render queue finished. Completed items will be skipped next time." + reset)
}
func runWithLoadingBar(label string, work func() error) error {
	started := time.Now()
	result := make(chan error, 1)
	go func() { result <- work() }()
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	position := 0
	fmt.Printf("%s%s %s 0s%s", dim, label, movingBar(position, 24, 5), reset)
	for {
		select {
		case err := <-result:
			fmt.Print("\r\x1b[2K")
			return err
		case <-ticker.C:
			position++
			fmt.Printf("\r%s%s %s %s%s", dim, label, movingBar(position, 24, 5), time.Since(started).Round(time.Second), reset)
		}
	}
}

var errMissingMap = errors.New("Wolfcam could not load map")
var errStalled = errors.New("render stalled")

func renderOne(wolf, cut, out string, requested int, depth bool) error {
	// Older scanners open their second argument for writing. Keep the demo out of that slot.
	raw, err := exec.CommandContext(stopCtx, filepath.Join(root, cfg.Scanner), "--span-ms", "NUL", cut).Output()
	var first, last int
	if _, e := fmt.Sscan(string(raw), &first, &last); err != nil || e != nil || last <= first || last-first > (requested+1)*1000 {
		return errors.New("Cannot measure cut snapshots. Check tools/frag_scan.exe and UDT.dll")
	}
	seconds := float64(last-first) / 1000
	if seconds < float64(requested)-0.5 {
		fmt.Printf("Cut contains %.3fs of the requested %ds. Validating against recorded snapshots.\n", seconds, requested)
	}
	// A separate home takes precedence over installed configs and isolates the PID file.
	name := fmt.Sprintf("dr_%x", time.Now().UnixNano())
	home := filepath.Join(cfg.WolfcamFolder, name)
	if err := os.Mkdir(home, 0755); err != nil {
		return err
	}
	if err := stageWorkshops(home); err != nil {
		return err
	}
	game := filepath.Join(home, "wolfcam-ql")
	demoDir := filepath.Join(game, "demos")
	videoDir := filepath.Join(home, "videos")
	if err := os.MkdirAll(demoDir, 0755); err != nil {
		return err
	}
	if err := os.Mkdir(videoDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(game, "gameend.cfg"), []byte("// Continue recording through intermission.\n"), 0644); err != nil {
		return err
	}
	stage := filepath.Join(demoDir, name+".dm_91")
	if e := copyFile(cut, stage); e != nil {
		return e
	}
	defer os.Remove(stage)
	video := filepath.Join(videoDir, name+".mp4")
	logPath := filepath.Join(videoDir, name+"-ffmpeg.log")
	depthLog := filepath.Join(videoDir, name+"-depth-ffmpeg.log")
	depthVideo := depthFile(video)
	commands := filepath.Join(game, "commandsRecord.cfg")
	depthMode := 0
	if depth {
		depthMode = 1
	}
	cfgText := fmt.Sprintf("seekclock 0:00;\nset cl_aviFrameRate %d;\nset cl_aviNoAudioHWOutput 1;\nset cl_aviAllowLargeFiles 1;\nset mme_saveDepth %d;\nset cl_aviPipeExtension mp4;\nset cl_aviPipeCommand \"-y -stats -c:v libx264 -preset medium -crf %d -pix_fmt yuv420p -c:a aac -b:a 192k -movflags +faststart\";\nvideo name %s pipe;\n", cfg.FPS, depthMode, cfg.CRF, name)
	if e := os.WriteFile(commands, []byte(cfgText), 0644); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(stopCtx)
	defer cancel()
	args := []string{"+set", "fs_homepath", name, "+set", "fs_searchWorkshops", "2", "+set", "cl_downloadWorkshops", "0", "+set", "logfile", "2", "+set", "s_useopenal", "0", "+set", "s_sdlWindowsForceDirectSound", "1", "+set", "cl_aviFrameRate", strconv.Itoa(cfg.FPS), "+set", "r_mode", "-1", "+set", "r_customWidth", strconv.Itoa(cfg.Width), "+set", "r_customHeight", strconv.Itoa(cfg.Height), "+set", "r_useFbo", "1", "+set", "cl_demoFileCheckSystem", "1", "+set", "quitdemo", "stopvideo; quit", "+set", "nextdemo", "vstr quitdemo", "+demo", name + ".dm_91"}
	cmd := exec.CommandContext(ctx, wolf, args...)
	cmd.Dir = cfg.WolfcamFolder
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	env := os.Environ()
	if cfg.FFmpegDir != "" {
		env = append(env, "PATH="+cfg.FFmpegDir+";"+os.Getenv("PATH"))
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	start := time.Now()
	lastChange := start
	var lastSize, lastDepthSize int64 = -1, -1
	depthFrames := 0
	frames := 0
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer fmt.Print("\r\x1b[2K")
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	fail := func(reason string) error { return fmt.Errorf("%s (FFmpeg log: %s)", reason, logPath) }
	for {
		select {
		case err := <-wait:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var exit *exec.ExitError
			crashed := errors.As(err, &exit) && uint32(exit.ExitCode()) == 0xc0000005
			if err != nil && !crashed {
				return fail(err.Error())
			}
			if crashed || depth {
				// FFmpeg can still be writing the MP4 trailer when Wolfcam exits.
				deadline := time.Now().Add(15 * time.Second)
				for {
					log, _ := os.ReadFile(logPath)
					finished := strings.Contains(string(log), "Lsize=")
					if depth {
						second, _ := os.ReadFile(depthLog)
						finished = finished && strings.Contains(string(second), "Lsize=")
					}
					if finished {
						break
					}
					if time.Now().After(deadline) {
						return fail("FFmpeg did not confirm completion of all requested layers")
					}
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(300 * time.Millisecond):
					}
				}
			}
			info, x := os.Stat(video)
			if x != nil || info.Size() < 100000 {
				return fail("Wolfcam produced no usable MP4")
			}
			if path, err := probeTool(); err == nil {
				frames, e := checkClip(ctx, path, video, seconds, crashed || depth, true)
				if e != nil {
					return fail(e.Error())
				}
				if depth {
					other, e := checkClip(ctx, path, depthVideo, seconds, true, false)
					if e != nil || frames != other {
						return fail("Missing or mismatched depth layer. Check " + depthLog)
					}
				}
			} else if crashed || depth {
				return fail("ffprobe required to validate this render")
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			tmp := out + ".part"
			defer os.Remove(tmp)
			if x = copyFile(video, tmp); x != nil {
				return x
			}
			if depth {
				layer := depthFile(out)
				partial := layer + ".part"
				defer os.Remove(partial)
				if x = copyFile(depthVideo, partial); x != nil {
					return x
				}
				if x = os.Rename(partial, layer); x != nil {
					return x
				}
			}
			if x = os.Rename(tmp, out); x != nil {
				return x
			}
			os.Remove(video)
			if depth {
				os.Remove(depthVideo)
				if !crashed {
					os.Remove(depthLog)
				}
			}
			if crashed {
				logFailure(name, fmt.Errorf("Recovered %s after Wolfcam exit 0xc0000005. Log: %s", out, logPath))
				fmt.Println("\r\x1b[2K" + yellow + "Wolfcam exited with 0xc0000005. Recovered the completed MP4." + reset)
			} else {
				os.Remove(logPath)
				_ = os.RemoveAll(home)
			}
			return nil
		case <-ticker.C:
			data, _ := os.ReadFile(logPath)
			if len(data) == 0 {
				console := filepath.Join(game, "qconsole.log")
				raw, _ := os.ReadFile(console)
				const marker = "ERROR: CM_LoadMap(): Couldn't load "
				if _, tail, ok := strings.Cut(string(raw), marker); ok {
					path, _, _ := strings.Cut(tail, "\n")
					cancel()
					<-wait
					return fmt.Errorf("%w %s (Wolfcam log: %s)", errMissingMap, strings.TrimSpace(path), console)
				}
				if time.Since(start) > 45*time.Second {
					cancel()
					<-wait
					return fmt.Errorf("Wolfcam did not start encoding in 45s (see %s): %w", console, errStalled)
				}
				fmt.Printf("\r\x1b[2KLoading Wolfcam %s %s", movingBar(int(time.Since(start).Seconds()), 28, 5), time.Since(start).Round(time.Second))
				continue
			}
			log := string(data)
			reason := ""
			if depth {
				second, _ := os.ReadFile(depthLog)
				layerLog := string(second)
				if i := strings.LastIndex(layerLog, "frame="); i >= 0 {
					var n int
					if _, err := fmt.Sscanf(layerLog[i+6:], "%d", &n); err == nil && n > depthFrames {
						depthFrames = n
						lastChange = time.Now()
					}
				}
				if st, err := os.Stat(depthVideo); err == nil && st.Size() > lastDepthSize {
					lastDepthSize = st.Size()
					lastChange = time.Now()
				}
				if strings.Contains(layerLog, "Conversion failed!") || strings.Contains(layerLog, "Unknown encoder") || strings.Contains(layerLog, "Error opening output") {
					reason = "Depth encoding failed. Check " + depthLog
				}
			}
			if strings.Contains(log, "experimental codecs are not enabled") {
				reason = "FFmpeg rejected AAC. Set ffmpeg_dir to a modern FFmpeg installation"
			} else if strings.Contains(log, "Conversion failed!") || strings.Contains(log, "Unknown encoder") || strings.Contains(log, "Error opening output") {
				reason = "FFmpeg failed"
			}
			if i := strings.LastIndex(log, "frame="); i >= 0 {
				var n int
				if _, err := fmt.Sscanf(log[i+6:], "%d", &n); err == nil && n > frames {
					frames = n
					lastChange = time.Now()
				}
			}
			if st, err := os.Stat(video); err == nil && st.Size() > lastSize {
				lastSize = st.Size()
				lastChange = time.Now()
			}
			if reason == "" && time.Since(lastChange) > 2*time.Minute {
				cancel()
				<-wait
				return fmt.Errorf("%w for two minutes (FFmpeg log: %s)", errStalled, logPath)
			}
			if reason == "" && float64(frames) > (seconds+3)*float64(cfg.FPS) {
				reason = "Encoded video exceeded the requested clip length"
			}
			if reason != "" {
				cancel()
				<-wait
				return fail(reason)
			}
			fmt.Printf("\r\x1b[2KEncoding %s %.1f/%.1fs  elapsed %s", progressBar(frames, int(math.Round(seconds*float64(cfg.FPS))), 28), float64(frames)/float64(cfg.FPS), seconds, time.Since(start).Round(time.Second))
		}
	}
}
func safe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	v := strings.Trim(b.String(), "_")
	if len(v) > 70 {
		v = v[:70]
	}
	if v == "" {
		v = "demo"
	}
	return v
}
func copyFile(src, dst string) error {
	in, e := os.Open(src)
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.Create(dst)
	if e != nil {
		return e
	}
	_, e = io.Copy(out, in)
	ce := out.Close()
	if e != nil {
		return e
	}
	return ce
}
func logFailure(name string, e error) {
	f, x := os.OpenFile(filepath.Join(root, "logs", "render-errors.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if x == nil {
		defer f.Close()
		fmt.Fprintf(f, "%s %s: %v\n", time.Now().Format(time.RFC3339), name, e)
	}
}
func status() {
	items, e := loadQueue()
	if e != nil {
		fmt.Println(yellow + "No candidate queue yet. Scan to create one." + reset)
		return
	}
	s := loadState()
	paired := 0
	done := 0
	for _, c := range uniqueCuts(items, s, true) {
		if complete(s, c, true) {
			paired++
		}
	}
	items = uniqueCuts(items, s, false)
	for _, c := range items {
		if complete(s, c, false) {
			done++
		}
	}
	fmt.Printf("Queue: %d candidates\nColor only: %d complete, %d remaining\nColor + depth: %d complete, %d remaining\n", len(items), done, len(items)-done, paired, len(items)-paired)
	fmt.Println("Queue file: " + queuePath())
	fmt.Println("Completed MP4s: " + filepath.Join(root, "rendered"))
	fmt.Println("Cut demos: " + filepath.Join(root, "candidate_demos"))
}
func openFolders() {
	for _, d := range []string{"candidate_demos", "rendered", "logs"} {
		_ = exec.Command("explorer.exe", filepath.Join(root, d)).Start()
	}
}
func editSettings() {
	_ = exec.Command("notepad.exe", filepath.Join(root, "config.json")).Run()
	if e := loadConfig(); e != nil {
		fmt.Println(red + "Could not reload config: " + e.Error() + reset)
		return
	}
	fmt.Println(green + "Settings reloaded." + reset)
}

func checkClip(ctx context.Context, path, video string, seconds float64, strict, requireAudio bool) (int, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(probeCtx, path, "-v", "error", "-show_entries", "stream=codec_name,width,height,avg_frame_rate,duration,nb_frames", "-of", "json", video).Output()
	var data struct {
		Streams []struct {
			Codec         string `json:"codec_name"`
			Width, Height int
			Rate          string `json:"avg_frame_rate"`
			Duration      string
			Frames        string `json:"nb_frames"`
		}
	}
	if err != nil || json.Unmarshal(raw, &data) != nil {
		return 0, errors.New("Cannot inspect the MP4 with ffprobe")
	}
	count := 0
	picture, sound := false, false
	for _, stream := range data.Streams {
		duration, e := strconv.ParseFloat(stream.Duration, 64)
		if e != nil || !(duration > 0 && duration <= seconds+3) {
			continue
		}
		if strict && math.Abs(duration-seconds) > 0.5 {
			continue
		}
		if stream.Codec == "aac" {
			sound = true
		}
		if stream.Codec != "h264" {
			continue
		}
		if strict {
			frames, _ := strconv.Atoi(stream.Frames)
			if stream.Width != cfg.Width || stream.Height != cfg.Height || stream.Rate != fmt.Sprintf("%d/1", cfg.FPS) || math.Abs(float64(frames)-duration*float64(cfg.FPS)) > 1 {
				continue
			}
		}
		count, _ = strconv.Atoi(stream.Frames)
		picture = true
	}
	if !picture || (strict && (count < 1 || (requireAudio && !sound))) {
		return 0, errors.New("MP4 did not pass clip validation. Leaving this clip pending")
	}
	return count, nil
}

var filters = [...]struct{ key, label string }{
	{"MULTI_FRAG_RAIL", "Double rails / multi-rails    2+ kills in one shot"},
	{"FLICK_RAIL", "Flick rails                  30° and 600°/s"},
	{"MID_AIR", "Mid-air frags                Rocket, grenade, BFG"},
	{"FRAG_RUN", "Frag sequences"},
	{"FLAG_CAPTURE", "Flag captures                Pickup through capture"},
	{"SNAP_RAIL", "Snap rails                   Includes damaging hits"},
	{"AIR_DIRECT", "Air rocket directs           300ms airborne, 55u rise/fall"},
	{"DIRECT_STREAK", "Rocket direct streaks        2+ launches ≤1.7s apart"},
	{"LG_DODGE", "Two-way LG tracking          23+ shots, est. 59%+"},
	{"WEAPON_COMBO", "Weapon combos                Hits within 1.3s"},
	{"LOW_HP", "Low HP highlights            ≤25 HP at event"},
	{"CLUTCH", "Clutch wins                  Clan Arena, 1v2 or harder"},
	{"LG_ACCURACY", "High-accuracy LG kills"},
	{"LG_PIN", "LG pin candidates            Sustained airborne hits"},
	{"KILL_SEQUENCE", "Quick kill sequences"},
	{"AIR_ROCKET", "Airborne rockets             Includes splash kills"},
	{"POV_KILL", "Every POV kill               Large queue"},
}

type picker struct {
	kills, accuracy       int
	cursor, width, height int
	checked               [len(filters)]bool
	confirmed             bool
}

func (m picker) Init() tea.Cmd { return nil }
func (m picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case tea.KeyMsg:
		switch v.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.cursor = (m.cursor + len(filters) - 1) % len(filters)
		case "down", "j":
			m.cursor = (m.cursor + 1) % len(filters)
		case "left", "right", "-", "+":
			step := 1
			if v.String() == "left" || v.String() == "-" {
				step = -1
			}
			switch filters[m.cursor].key {
			case "KILL_SEQUENCE", "FRAG_RUN":
				m.kills = max(3, min(10, m.kills+step))
			case "LG_ACCURACY":
				m.accuracy = max(30, min(100, m.accuracy+step*5))
			}
		case " ":
			m.checked[m.cursor] = !m.checked[m.cursor]
		case "a":
			for i := range filters {
				m.checked[i] = true
			}
		case "x":
			m.checked = [len(filters)]bool{}
		case "enter":
			for _, on := range m.checked {
				if on {
					m.confirmed = true
					return m, tea.Quit
				}
			}
		}
	}
	return m, nil
}
func (m picker) View() string {
	rows := []string{uiTitleStyle.Render("SCAN DEMOS   /   UDT PATTERNS")}
	for i, f := range filters {
		if i == 5 {
			rows = append(rows, uiTitleStyle.Render("EXTRA FILTERS"))
		}
		mark := "[ ] "
		if m.checked[i] {
			mark = "[✓] "
		}
		style := uiNormalStyle
		if i == m.cursor {
			style = uiSelectedStyle
		}
		label := f.label
		switch f.key {
		case "FRAG_RUN":
			label = fmt.Sprintf("Frag sequences %d+      4s max gap", m.kills)
		case "KILL_SEQUENCE":
			label = fmt.Sprintf("Quick kill sequences %d+      3.5s max gap", m.kills)
		case "LG_ACCURACY":
			label = fmt.Sprintf("LG kills ≥%d%% (est.)      12+ shots", m.accuracy)
		}
		if m.width < 66 {
			label = strings.Split(label, "  ")[0]
		}
		rows = append(rows, style.Render(mark+label))
	}
	rows = append(rows, "", uiHelpStyle.Render("↑↓ Move   Space Toggle   A All   X Clear"), uiHelpStyle.Render("←→ Adjust kills or LG %   Enter Scan   Esc Back"))
	if m.height > 0 && len(rows) > m.height {
		visible := max(1, m.height-3)
		start := max(0, min(m.cursor-visible/2, len(filters)-visible))
		list := []string{rows[0]}
		for i := start; i < min(len(filters), start+visible); i++ {
			idx := i + 1
			if i >= 5 {
				idx++
			}
			list = append(list, rows[idx])
		}
		rows = append(list, rows[len(rows)-2:]...)
	}
	body := strings.Join(rows, "\n")
	if m.height >= 26 && m.width >= 66 {
		body = uiPanelStyle.Render(body)
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body)
}

// Mount local workshop packages in the isolated home without changing Wolfcam settings.
func stageWorkshops(home string) error {
	prior, _ := filepath.Glob(filepath.Join(cfg.WolfcamFolder, "dr_*", "workshop"))
	sources := []string{filepath.Join(cfg.WolfcamFolder, "workshop")}
	for i := len(prior) - 1; i >= 0; i-- {
		sources = append(sources, prior[i])
	}
	for _, dir := range sources {
		packages, _ := filepath.Glob(filepath.Join(dir, "*", "*.pk3"))
		for _, src := range packages {
			id := filepath.Base(filepath.Dir(src))
			if _, err := strconv.ParseUint(id, 10, 64); err != nil {
				continue
			}
			dst := filepath.Join(home, "workshop", id, filepath.Base(src))
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
				return err
			}
			if err := os.Link(src, dst); err != nil {
				if err := copyFile(src, dst); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
