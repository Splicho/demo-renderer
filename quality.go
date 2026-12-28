package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var modes = []string{"Bangers only", "High quality", "All candidates", "Custom"}
var options = []string{"Live play only", "Require enemy and recorder POV", "Skip stationary targets", "Merge overlapping fights", "Exclude previous renders", "Include nonlethal hits", "Rank by difficulty"}

type quality struct {
	mode, cursor, threshold, w, h int
	flags                         [7]bool
	ok                            bool
}

func (q *quality) preset(i int) {
	q.mode = i
	q.threshold = []int{85, 75, 0, 85}[i]
	for j := range q.flags {
		q.flags[j] = i != 2 || j == 5
	}
}
func (q quality) Init() tea.Cmd { return nil }
func (q quality) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		q.w, q.h = v.Width, v.Height
	case tea.KeyMsg:
		switch v.String() {
		case "esc", "q", "ctrl+c":
			return q, tea.Quit
		case "enter":
			q.ok = true
			return q, tea.Quit
		case "up", "k":
			q.cursor = (q.cursor + 8) % 9
		case "down", "j":
			q.cursor = (q.cursor + 1) % 9
		case "1", "2", "3", "4":
			q.preset(int(v.String()[0] - '1'))
		case "left", "right", " ":
			d := 1
			if v.String() == "left" {
				d = -1
			}
			if q.cursor == 0 {
				q.preset((q.mode + 4 + d) % 4)
			} else if q.cursor == 1 {
				q.mode = 3
				q.threshold = min(100, max(0, q.threshold+d*5))
			} else {
				q.mode = 3
				q.flags[q.cursor-2] = !q.flags[q.cursor-2]
			}
		}
	}
	return q, nil
}
func (q quality) View() string {
	rows := []string{uiTitleStyle.Render("SCAN QUALITY"), "1 Bangers   2 High quality   3 All   4 Custom", ""}
	labels := []string{"‹ " + modes[q.mode] + " ›", fmt.Sprintf("Minimum score   %d / 100", q.threshold)}
	for i, k := range options {
		prefix := "[ ] "
		if q.flags[i] {
			prefix = "[✓] "
		}
		labels = append(labels, prefix+k)
	}
	for i, l := range labels {
		style := uiNormalStyle
		if i == q.cursor {
			style = uiSelectedStyle
		}
		rows = append(rows, style.Render(l))
	}
	rows = append(rows, "", uiHelpStyle.Render("↑↓ Move   ←→ Adjust   Space Toggle   Enter Patterns"))
	body := strings.Join(rows, "\n")
	if q.w > 58 && q.h >= 19 {
		body = uiPanelStyle.Render(body)
	}
	return lipgloss.Place(q.w, q.h, lipgloss.Center, lipgloss.Center, body)
}

type metrics struct {
	live, enemy, speed, dist, angle, fast, hp, armor, air, z, flight, launch, serial, rail, shots, hits, matched, turns, otherTurns, lateral, otherLateral, medianRange, ground, otherGround, relative, burst, samples int
}
type moment struct {
	Candidate
	start, end int
	m          metrics
	known      bool
}

func decodeMetrics(raw string) (m metrics, ok bool) {
	f := strings.Fields(raw)
	fields := []*int{&m.live, &m.enemy, &m.speed, &m.dist, &m.angle, &m.fast, &m.hp, &m.armor, &m.air, &m.z, &m.flight, &m.launch, &m.serial, &m.rail, &m.shots, &m.hits, &m.matched, &m.turns, &m.otherTurns, &m.lateral, &m.otherLateral, &m.medianRange, &m.ground, &m.otherGround, &m.relative, &m.burst, &m.samples}
	if len(f) != len(fields) {
		return m, false
	}
	for i, s := range f {
		v, e := strconv.Atoi(s)
		if e != nil {
			return m, false
		}
		*fields[i] = v
	}
	return m, true
}
func eligible(h moment, q quality) bool {
	return (!q.flags[0] || h.known && h.m.live == 1) && (!q.flags[1] || h.known && h.m.enemy == 1) && (!q.flags[2] || h.known && h.m.speed >= 60)
}
func rate(h moment) (int, string) {
	m := h.m
	if !h.known {
		return 0, "POV data unavailable"
	}
	score := 26
	evidence := fmt.Sprintf("%s, range %d, target speed %d", h.Weapon, m.dist, m.speed)
	switch h.Weapon {
	case "railgun":
		if m.angle >= 18 {
			score = 44 + min(30, m.angle*2/3) + min(18, m.fast/50) + min(10, max(0, m.dist)/120)
			if m.fast < 220 {
				score = min(score, 70)
			}
			evidence += fmt.Sprintf(", %d° in ≤250ms, peak %d°/s", m.angle, m.fast)
		}
	case "rocket_direct":
		score = 45 + min(18, m.flight/45) + min(20, m.air/25) + min(15, m.z/7)
		if m.air < 300 || m.z < 55 || m.flight < 180 {
			score = min(score, 72)
		}
		evidence += fmt.Sprintf(", airborne %dms, vertical span %du, est. flight %du", m.air, m.z, m.flight)
	case "lightning":
		if m.shots >= 12 {
			pct := 100 * m.hits / m.shots
			score = 20 + min(28, pct/3) + min(18, m.shots/2) + min(16, 4*(m.turns+m.otherTurns)) + min(12, m.relative/20) + min(8, m.medianRange/60)
			if !twoWay(m) {
				score = min(72, score)
			}
			evidence += fmt.Sprintf(", est. %d/%d (%d%%), reversals %d/%d, lateral speed %d/%d, median range %d", m.hits, m.shots, pct, m.turns, m.otherTurns, m.lateral, m.otherLateral, m.medianRange)
		}
	case "grenade":
		score = 68 + min(22, m.air/25)
	case "gauntlet":
		score = 60
	case "plasma":
		score = 45 + min(30, m.air/20)
	}
	if m.hp > 0 && m.hp <= 25 {
		evidence += fmt.Sprintf(", %d HP / %d armor at event", m.hp, m.armor)
		if score >= 75 {
			score += 2
		}
	}
	if h.Kills == 0 {
		evidence += " (estimated hit, no confirmed kill)"
	}
	return min(100, score), evidence
}
func twoWay(m metrics) bool {
	return m.shots >= 23 && m.hits*100 >= 59*m.shots && m.matched*5 >= m.hits*4 && m.samples*5 >= m.shots*4 && m.turns >= 2 && m.otherTurns >= 2 && m.lateral >= 110 && m.otherLateral >= 110 && m.medianRange >= 185 && m.ground >= 60 && m.otherGround >= 60 && m.relative >= 120
}
func finish(h moment, score int, why string) Candidate {
	c := h.Candidate
	c.Score = min(100, score)
	c.Evidence = why
	c.Start = math.Max(0, float64(h.start)/1000-5)
	c.End = float64(h.end)/1000 + 5
	c.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%s|%.3f|%.3f", c.Demo, c.Game, c.Category, c.Victim, c.Start, c.End))))[:16]
	return c
}

func scoreGroup(group []moment, selected map[string]bool, q quality) []Candidate {
	sort.SliceStable(group, func(i, j int) bool { return group[i].end < group[j].end })
	var hits []moment
	killed := map[string]bool{}
	key := func(h moment) string { return fmt.Sprintf("%d/%s/%s", h.end, h.Victim, h.Weapon) }
	for _, h := range group {
		if h.Category == "POV_KILL" {
			killed[key(h)] = true
		}
	}
	for _, h := range group {
		if h.Category == "POV_KILL" || q.flags[5] && (h.Category == "ROCKET_HIT" || h.Category == "RAIL_HIT") && !killed[key(h)] {
			hits = append(hits, h)
		}
	}
	var result []Candidate
	add := func(h moment, tag string, score int, why string) {
		if !selected[tag] || score < q.threshold {
			return
		}
		h.Category = tag
		result = append(result, finish(h, score, why))
	}
	var prev, rocket moment
	streak, first, streakKills := 0, 0, 0
	for _, h := range hits {
		if !eligible(h, q) {
			streak = 0
			prev = moment{}
			continue
		}
		score, why := rate(h)
		if h.Kills == 1 {
			add(h, "POV_KILL", score, why)
		}
		if h.Weapon == "railgun" && h.m.angle >= 18 {
			add(h, "SNAP_RAIL", score, why)
		}
		if h.Weapon == "lightning" && twoWay(h.m) {
			lg := h
			lg.start = h.m.burst
			add(lg, "LG_DODGE", score, why)
		}
		if h.m.hp > 0 && h.m.hp <= 25 {
			add(h, "LOW_HP", score, why)
		}
		if h.Weapon == "rocket_direct" && h.m.launch > 0 && h.end-h.m.launch <= 2500 {
			r := h
			r.start = h.m.launch
			if h.m.air >= 300 && h.m.z >= 55 && h.m.flight >= 180 {
				add(r, "AIR_DIRECT", score, why)
			}
			if streak > 0 && h.m.serial == rocket.m.serial+1 && h.m.launch > rocket.m.launch && h.m.launch-rocket.m.launch <= 1700 {
				streak++
				streakKills += h.Kills
			} else {
				streak = 1
				first = h.m.launch
				streakKills = h.Kills
			}
			rocket = h
			if streak >= 2 {
				r.start = first
				r.Kills = streakKills
				add(r, "DIRECT_STREAK", min(99, 55+streak*9+min(12, h.m.flight/50)+min(12, h.m.air/30)), fmt.Sprintf("%d consecutive rocket directs, %s", streak, why))
			}
		}
		if prev.Weapon != "" && strings.Split(prev.Weapon, "_")[0] != strings.Split(h.Weapon, "_")[0] && h.end > prev.end && h.end-prev.end <= 1300 && h.Weapon != "other" && prev.Weapon != "other" {
			combo := h
			combo.start = prev.end
			combo.Kills += prev.Kills
			combo.Weapon = prev.Weapon + " + " + h.Weapon
			prior, _ := rate(prev)
			add(combo, "WEAPON_COMBO", max(55, max(prior, score))+min(16, (1500-h.end+prev.end)/75), fmt.Sprintf("%s in %dms, %s", combo.Weapon, h.end-prev.end, why))
		}
		prev = h
	}
	for _, h := range group {
		if !selected[h.Category] || h.Category == "POV_KILL" {
			continue
		}
		var valid []moment
		best, invalid := 0, false
		why := ""
		i := sort.Search(len(hits), func(i int) bool { return hits[i].end >= h.start })
		for ; i < len(hits) && hits[i].end <= h.end; i++ {
			k := hits[i]
			if k.Kills == 0 {
				continue
			}
			if (h.Category == "LG_ACCURACY" || h.Category == "LG_PIN") && (k.Weapon != "lightning" || k.end != h.end) {
				continue
			}
			if h.Category == "FLICK_RAIL" || h.Category == "MULTI_FRAG_RAIL" {
				if k.Weapon != "railgun" {
					continue
				}
			}
			if h.Victim != "-1" && k.Victim != h.Victim {
				continue
			}
			if !eligible(k, q) {
				invalid = true
				continue
			}
			valid = append(valid, k)
			if score, desc := rate(k); score > best || why == "" {
				best = score
				why = desc
			}
		}
		if (len(valid) == 0 || invalid) && (q.flags[0] || q.flags[1] || q.flags[2]) {
			continue
		}
		n := len(valid)
		span := h.end - h.start
		if n > 0 {
			h.Kills = n
		}
		switch h.Category {
		case "FRAG_RUN", "KILL_SEQUENCE", "CLUTCH":
			tempo := min(18, 18000*max(0, n-1)/max(1000, span))
			chain := 32 + min(44, n*8) + tempo

			best = max(chain, best+min(8, n*2))
			why = fmt.Sprintf("%d kills in %.2fs, strongest action %s", n, float64(span)/1000, why)
		case "MULTI_FRAG_RAIL":
			if q.threshold > 0 && (n < 2 || valid[0].m.rail != h.end) {
				continue
			}
			if n >= 2 && valid[0].m.rail == h.end {
				best = max(best, 81+5*(n-2)+min(10, valid[0].m.dist/100))
				why = fmt.Sprintf("%d rail kills on one trail, %s", n, why)
			}
		case "LG_PIN":
			if n > 0 {
				best = max(best, 60+min(24, span/30)+min(12, valid[n-1].m.hits/2))
				why = fmt.Sprintf("%dms pin candidate, %s", span, why)
			}
		case "MID_AIR":
			if n > 0 {
				best += 5
			}
		}
		add(h, h.Category, best, why)
	}
	return result
}

type interval struct {
	Demo, Game string
	Start, End float64
}

func history() ([]interval, error) {
	file := filepath.Join(root, "render-history.json")
	var past []interval
	b, e := os.ReadFile(file)
	if e == nil {
		if e = json.Unmarshal(b, &past); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	known := map[interval]bool{}
	for _, v := range past {
		known[v] = true
	}
	queue, e := loadQueue()
	if e != nil && !os.IsNotExist(e) {
		return nil, e
	}
	state := loadState()
	done := map[string]bool{}
	for k := range state.Done {
		done[strings.Split(k, "@")[0]] = true
	}
	for _, c := range queue {
		id := c.ID
		if id == "" {
			id = strconv.Itoa(c.Rank)
		}
		if !done[id] {
			continue
		}
		v := interval{c.Demo, c.Game, c.Start, c.End}
		if !known[v] {
			past = append(past, v)
			known[v] = true
		}
	}
	b, e = json.Marshal(past)
	if e != nil {
		return nil, e
	}
	if e = os.WriteFile(file+".tmp", b, 0644); e != nil {
		return nil, e
	}
	return past, os.Rename(file+".tmp", file)
}
func shortlist(items []Candidate, q quality) ([]Candidate, error) {
	past, e := history()
	if e != nil {
		return nil, e
	}
	byDemo := map[string][]interval{}
	for _, p := range past {
		byDemo[strings.ToLower(p.Demo)] = append(byDemo[strings.ToLower(p.Demo)], p)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Demo != b.Demo {
			return a.Demo < b.Demo
		}
		if a.Game != b.Game {
			return a.Game < b.Game
		}
		return a.Start < b.Start
	})
	out := []Candidate{}
	for _, c := range items {
		skip := false
		if q.flags[4] {
			for _, p := range byDemo[strings.ToLower(c.Demo)] {
				if (p.Game == "" || p.Game == c.Game) && p.End > c.Start && p.Start < c.End {
					skip = true
					break
				}
			}
		}
		if skip {
			continue
		}
		if len(out) > 0 {
			a := &out[len(out)-1]
			if a.Demo == c.Demo && a.Game == c.Game && ((c.Start == a.Start && c.End == a.End) || (q.flags[3] && c.Start < a.End-6)) {
				start, end := a.Start, max(c.End, a.End)
				tags := a.Category
				if !strings.Contains("+"+tags+"+", "+"+c.Category+"+") {
					tags += "+" + c.Category
				}
				kills := max(c.Kills, a.Kills)
				if c.Score > a.Score {
					*a = c
				}
				a.Category = tags
				a.Start = start
				a.End = end
				a.Kills = kills
				a.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%.3f|%.3f", a.Demo, a.Game, start, end))))[:16]
				continue
			}
		}
		out = append(out, c)
	}
	if q.flags[6] {
		sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	}
	return out, nil
}

func tier(n int) string {
	switch {
	case n >= 90:
		return "Exceptional"
	case n >= 80:
		return "Banger"
	case n >= 70:
		return "Review"
	default:
		return "Below 70"
	}
}
