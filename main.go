package main

import (
	"bufio"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/net/html"
)

// LogEntry represents a parsed CDN log entry
type LogEntry struct {
	IP        string
	Time      string
	Method    string
	URL       string
	Status    int
	Size      int64
	Referer   string
	UserAgent string
}

// Statistics holds all computed statistics
type Statistics struct {
	TotalRequests int
	TotalBytes    int64
	TopIPs        []IPStat
	TopUAs        []UAStat
	TopResources  []ResourceStat
	TopBlockedUAs []UAStat
}

// IPStat represents statistics for an IP
type IPStat struct {
	IP       string
	Count    int
	Bytes    int64
	Owner    string
	Queried  bool
}

// UAStat represents statistics for a User-Agent
type UAStat struct {
	UserAgent string
	Count     int
	Bytes     int64
}

// ResourceStat represents statistics for a resource
type ResourceStat struct {
	URL   string
	Count int
	Bytes int64
}

// Log parser regex
var logRegex = regexp.MustCompile(`^(\S+) - - \[([^\]]+)\] "(\S+) (\S+) \S+" (\d+) (\d+) "([^"]*)" "([^"]*)"$`)

// Styles
var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#7D56F4")).
			Padding(0, 1)

	activeTabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7D56F4")).
			Bold(true).
			Underline(true).
			Padding(0, 2)

	inactiveTabStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#666666")).
			Padding(0, 2)

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#00ADD8"))

	footerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#888888")).
			Padding(0, 1)
)

// Screen names
var screens = []string{
	"Overview",
	"Top IPs",
	"Top UAs",
	"Top Resources",
	"Blocked UAs",
}

// Load complete message
type loadMsg struct {
	stats Statistics
	err   error
}

// Model represents the application state
type Model struct {
	stats          Statistics
	currentTab     int
	viewports      []viewport.Model
	ready          bool
	topN           int
	files          []string
	loading        bool
	spinner        spinner.Model
	width          int
	height         int
}

// Parse log line
func parseLine(line string) (*LogEntry, error) {
	matches := logRegex.FindStringSubmatch(line)
	if len(matches) < 9 {
		return nil, fmt.Errorf("invalid log format")
	}

	entry := &LogEntry{
		IP:        matches[1],
		Time:      matches[2],
		Method:    matches[3],
		URL:       matches[4],
		Referer:   matches[7],
		UserAgent: matches[8],
	}

	// Parse status code
	var status int
	fmt.Sscanf(matches[5], "%d", &status)
	entry.Status = status

	// Parse size
	var size int64
	fmt.Sscanf(matches[6], "%d", &size)
	entry.Size = size

	return entry, nil
}

// Parse all log files
func parseFiles(files []string) ([]LogEntry, error) {
	var entries []LogEntry

	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return nil, fmt.Errorf("cannot open file %s: %v", file, err)
		}

		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				continue
			}

			entry, err := parseLine(line)
			if err != nil {
				continue
			}
			entries = append(entries, *entry)
		}

		f.Close()
		if scanner.Err() != nil {
			return nil, scanner.Err()
		}
	}

	return entries, nil
}

// Compute statistics from entries
func computeStats(entries []LogEntry, topN int) Statistics {
	stats := Statistics{}

	// Basic counts
	stats.TotalRequests = len(entries)
	for _, e := range entries {
		stats.TotalBytes += e.Size
	}

	// IP counts
	ipMap := make(map[string]*IPStat)
	for _, e := range entries {
		if _, exists := ipMap[e.IP]; !exists {
			ipMap[e.IP] = &IPStat{IP: e.IP}
		}
		ipMap[e.IP].Count++
		ipMap[e.IP].Bytes += e.Size
	}

	// Sort IPs by count
	var ipStats []IPStat
	for _, stat := range ipMap {
		ipStats = append(ipStats, *stat)
	}
	sort.Slice(ipStats, func(i, j int) bool {
		return ipStats[i].Count > ipStats[j].Count
	})
	if len(ipStats) > topN {
		ipStats = ipStats[:topN]
	}
	stats.TopIPs = ipStats

	// UA counts
	uaMap := make(map[string]*UAStat)
	for _, e := range entries {
		if _, exists := uaMap[e.UserAgent]; !exists {
			uaMap[e.UserAgent] = &UAStat{UserAgent: e.UserAgent}
		}
		uaMap[e.UserAgent].Count++
		uaMap[e.UserAgent].Bytes += e.Size
	}

	var uaStats []UAStat
	for _, stat := range uaMap {
		uaStats = append(uaStats, *stat)
	}
	sort.Slice(uaStats, func(i, j int) bool {
		return uaStats[i].Count > uaStats[j].Count
	})
	if len(uaStats) > topN {
		uaStats = uaStats[:topN]
	}
	stats.TopUAs = uaStats

	// Resource counts
	resourceMap := make(map[string]*ResourceStat)
	for _, e := range entries {
		if _, exists := resourceMap[e.URL]; !exists {
			resourceMap[e.URL] = &ResourceStat{URL: e.URL}
		}
		resourceMap[e.URL].Count++
		resourceMap[e.URL].Bytes += e.Size
	}

	var resourceStats []ResourceStat
	for _, stat := range resourceMap {
		resourceStats = append(resourceStats, *stat)
	}
	sort.Slice(resourceStats, func(i, j int) bool {
		return resourceStats[i].Count > resourceStats[j].Count
	})
	if len(resourceStats) > topN {
		resourceStats = resourceStats[:topN]
	}
	stats.TopResources = resourceStats

	// Blocked UA counts (status 403, 404, etc.)
 blockedUAMap := make(map[string]*UAStat)
	for _, e := range entries {
		if e.Status >= 400 && e.Status < 500 {
			if _, exists := blockedUAMap[e.UserAgent]; !exists {
				blockedUAMap[e.UserAgent] = &UAStat{UserAgent: e.UserAgent}
			}
			blockedUAMap[e.UserAgent].Count++
			blockedUAMap[e.UserAgent].Bytes += e.Size
		}
	}

	var blockedUAStats []UAStat
	for _, stat := range blockedUAMap {
		blockedUAStats = append(blockedUAStats, *stat)
	}
	sort.Slice(blockedUAStats, func(i, j int) bool {
		return blockedUAStats[i].Count > blockedUAStats[j].Count
	})
	if len(blockedUAStats) > topN {
		blockedUAStats = blockedUAStats[:topN]
	}
	stats.TopBlockedUAs = blockedUAStats

	return stats
}

// Query IP ownership using dig
func queryIPOwner(ip string) string {
	// Try to get IP info using dig (reverse DNS lookup)
	cmd := exec.Command("dig", "+short", "-x", ip)
	output, err := cmd.Output()
	if err != nil || len(output) == 0 {
		// Try whois lookup if dig fails
		cmd = exec.Command("whois", ip)
		output, err = cmd.Output()
		if err != nil {
			return "Unknown"
		}
		// Parse whois output for organization/country
		lines := strings.Split(string(output), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "OrgName:") ||
				strings.HasPrefix(line, "Organization:") ||
				strings.HasPrefix(line, "country:") ||
				strings.HasPrefix(line, "Country:") {
				return strings.TrimSpace(strings.Split(line, ":")[1])
			}
		}
		return "Unknown"
	}

	result := strings.TrimSpace(string(output))
	if result == "" {
		return "Unknown"
	}
	// Remove trailing dot from PTR record
	if strings.HasSuffix(result, ".") {
		result = result[:len(result)-1]
	}
	return result
}

// Format bytes to human readable
func formatBytes(bytes int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
		TB = GB * 1024
	)

	if bytes >= TB {
		return fmt.Sprintf("%.2f TB", float64(bytes)/TB)
	}
	if bytes >= GB {
		return fmt.Sprintf("%.2f GB", float64(bytes)/GB)
	}
	if bytes >= MB {
		return fmt.Sprintf("%.2f MB", float64(bytes)/MB)
	}
	if bytes >= KB {
		return fmt.Sprintf("%.2f KB", float64(bytes)/KB)
	}
	return fmt.Sprintf("%d B", bytes)
}

// CDN pricing tiers (中国大陆阶梯计价)
var pricingTiers = []struct {
	limitGB float64
	price   float64
	label   string
}{
	{3 * 1024, 0.23, "[0GB, 3TB)"},
	{10 * 1024, 0.22, "[3TB, 10TB)"},
	{50 * 1024, 0.21, "[10TB, 50TB)"},
	{200 * 1024, 0.20, "[50TB, 200TB)"},
	{500 * 1024, 0.18, "[200TB, 500TB)"},
	{-1, 0.15, "[500TB, +∞)"},
}

// Calculate CDN cost based on tiered pricing
func calculateCost(bytes int64) (float64, string) {
	const GB = 1024 * 1024 * 1024

	// Convert to GB
	totalGB := float64(bytes) / float64(GB)

	var cost float64
	var tierInfo string
	remainingGB := totalGB
	prevLimit := 0.0

	for i, tier := range pricingTiers {
		var tierGB float64

		if tier.limitGB == -1 {
			tierGB = remainingGB
		} else {
			tierGB = remainingGB
			tierCapacity := tier.limitGB - prevLimit
			if tierGB > tierCapacity {
				tierGB = tierCapacity
			}
		}

		if tierGB > 0 {
			cost += tierGB * tier.price
			remainingGB -= tierGB
			prevLimit = tier.limitGB

			// Record tier info for display
			if i == 0 && totalGB < tier.limitGB {
				tierInfo = fmt.Sprintf("Tier: %s @ %.2f元/GB", tier.label, tier.price)
			} else if totalGB >= tier.limitGB && (i == len(pricingTiers)-1 || totalGB < pricingTiers[i+1].limitGB) {
				tierInfo = fmt.Sprintf("Tier: %s @ %.2f元/GB", tier.label, tier.price)
			}
		}

		if remainingGB <= 0 {
			break
		}
	}

	if tierInfo == "" {
		tierInfo = fmt.Sprintf("Tier: %s @ %.2f元/GB", pricingTiers[0].label, pricingTiers[0].price)
	}

	return cost, tierInfo
}

// Load files command
func loadFilesCmd(files []string, topN int) tea.Cmd {
	return tea.Batch(
		spinner.Tick,
		func() tea.Msg {
			entries, err := parseFiles(files)
			if err != nil {
				return loadMsg{err: err}
			}

			stats := computeStats(entries, topN)

			// Query IP ownership for top IPs
			var wg sync.WaitGroup
			for i := range stats.TopIPs {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					stats.TopIPs[idx].Owner = queryIPOwner(stats.TopIPs[idx].IP)
					stats.TopIPs[idx].Queried = true
				}(i)
			}
			wg.Wait()

			return loadMsg{stats: stats}
		},
	)
}

// Initial model
func initialModel(files []string, topN int) Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4"))

	return Model{
		files:     files,
		topN:      topN,
		loading:   true,
		spinner:   s,
		viewports: make([]viewport.Model, len(screens)),
	}
}

// Init
func (m Model) Init() tea.Cmd {
	return loadFilesCmd(m.files, m.topN)
}

// Update
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case loadMsg:
		if msg.err != nil {
			// Error loading files
			m.loading = false
			m.ready = false
			return m, nil
		}
		m.stats = msg.stats
		m.loading = false
		m.ready = true

		// Initialize viewports with content
		for i := range m.viewports {
			m.viewports[i] = viewport.New(m.width, m.height-6)
			m.viewports[i].SetContent(m.getScreenContent(i))
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		if m.ready {
			// Only update current viewport, not all viewports
			m.viewports[m.currentTab], _ = m.viewports[m.currentTab].Update(msg)
			m.viewports[m.currentTab].Width = m.width
			m.viewports[m.currentTab].Height = m.height - 6
			m.viewports[m.currentTab].SetContent(m.getScreenContent(m.currentTab))
		}
		return m, nil

	case tea.KeyMsg:
		if m.loading {
			if msg.String() == "q" || msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "[", "left", "h":
			m.currentTab--
			if m.currentTab < 0 {
				m.currentTab = len(screens) - 1
			}

		case "]", "right", "l":
			m.currentTab++
			if m.currentTab >= len(screens) {
				m.currentTab = 0
			}

		case "1":
			m.currentTab = 0
		case "2":
			m.currentTab = 1
		case "3":
			m.currentTab = 2
		case "4":
			m.currentTab = 3
		case "5":
			m.currentTab = 4
		}
	}

	// Update viewport for current tab
	if m.ready {
		var cmd tea.Cmd
		m.viewports[m.currentTab], cmd = m.viewports[m.currentTab].Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

// Get screen content
func (m Model) getScreenContent(screen int) string {
	switch screen {
	case 0:
		return m.renderOverview()
	case 1:
		return m.renderTopIPs()
	case 2:
		return m.renderTopUAs()
	case 3:
		return m.renderTopResources()
	case 4:
		return m.renderBlockedUAs()
	}
	return ""
}

// Render overview screen
func (m Model) renderOverview() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render("QingCloud CDN Log Analysis Overview"))
	sb.WriteString("\n\n")

	sb.WriteString(headerStyle.Render("Files Analyzed: "))
	sb.WriteString(fmt.Sprintf("%d\n", len(m.files)))
	for _, f := range m.files {
		sb.WriteString(fmt.Sprintf("  - %s\n", f))
	}
	sb.WriteString("\n")

	sb.WriteString(headerStyle.Render("Total Requests: "))
	sb.WriteString(fmt.Sprintf("%d\n", m.stats.TotalRequests))
	sb.WriteString("\n")

	sb.WriteString(headerStyle.Render("Total Traffic: "))
	sb.WriteString(fmt.Sprintf("%s\n", formatBytes(m.stats.TotalBytes)))
	sb.WriteString("\n")

	// Calculate and display cost
	cost, tierInfo := calculateCost(m.stats.TotalBytes)
	sb.WriteString(headerStyle.Render("Estimated Cost: "))
	sb.WriteString(fmt.Sprintf("%.2f 元 (CNY)\n", cost))
	sb.WriteString(fmt.Sprintf("  %s\n", tierInfo))
	sb.WriteString("\n")

	sb.WriteString(headerStyle.Render("Top N Setting: "))
	sb.WriteString(fmt.Sprintf("%d\n", m.topN))
	sb.WriteString("\n")

	sb.WriteString("\n")
	sb.WriteString("Navigation:\n")
	sb.WriteString("  [ / ] or Left/Right - Switch screens\n")
	sb.WriteString("  Up/Down or j/k      - Scroll content\n")
	sb.WriteString("  1-5                 - Jump to screen\n")
	sb.WriteString("  q                   - Quit\n")

	return sb.String()
}

// Render top IPs screen
func (m Model) renderTopIPs() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render(fmt.Sprintf("Top %d IPs", m.topN)))
	sb.WriteString("\n\n")

	sb.WriteString(headerStyle.Render(fmt.Sprintf("%-18s %10s %15s %s", "IP", "Requests", "Traffic", "Owner")))
	sb.WriteString("\n")
	sb.WriteString(strings.Repeat("-", 80))
	sb.WriteString("\n")

	for _, ip := range m.stats.TopIPs {
		owner := ip.Owner
		if !ip.Queried {
			owner = "Querying..."
		}
		sb.WriteString(fmt.Sprintf("%-18s %10d %15s %s\n",
			ip.IP, ip.Count, formatBytes(ip.Bytes), owner))
	}

	return sb.String()
}

// Render top UAs screen
func (m Model) renderTopUAs() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render(fmt.Sprintf("Top %d User Agents", m.topN)))
	sb.WriteString("\n\n")

	sb.WriteString(headerStyle.Render(fmt.Sprintf("%10s %15s   %s", "Requests", "Traffic", "User Agent")))
	sb.WriteString("\n")
	sb.WriteString(strings.Repeat("-", 120))
	sb.WriteString("\n")

	for _, ua := range m.stats.TopUAs {
		sb.WriteString(fmt.Sprintf("%10d %15s   %s\n",
			ua.Count, formatBytes(ua.Bytes), ua.UserAgent))
	}

	return sb.String()
}

// Render top resources screen
func (m Model) renderTopResources() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render(fmt.Sprintf("Top %d Resources", m.topN)))
	sb.WriteString("\n\n")

	sb.WriteString(headerStyle.Render(fmt.Sprintf("%10s %15s   %s", "Requests", "Traffic", "URL")))
	sb.WriteString("\n")
	sb.WriteString(strings.Repeat("-", 120))
	sb.WriteString("\n")

	for _, r := range m.stats.TopResources {
		sb.WriteString(fmt.Sprintf("%10d %15s   %s\n",
			r.Count, formatBytes(r.Bytes), r.URL))
	}

	return sb.String()
}

// Render blocked UAs screen
func (m Model) renderBlockedUAs() string {
	var sb strings.Builder

	sb.WriteString(titleStyle.Render(fmt.Sprintf("Top %d Blocked User Agents (4xx)", m.topN)))
	sb.WriteString("\n\n")

	if len(m.stats.TopBlockedUAs) == 0 {
		sb.WriteString("No blocked requests found.\n")
		return sb.String()
	}

	sb.WriteString(headerStyle.Render(fmt.Sprintf("%10s %15s   %s", "Requests", "Traffic", "User Agent")))
	sb.WriteString("\n")
	sb.WriteString(strings.Repeat("-", 120))
	sb.WriteString("\n")

	for _, ua := range m.stats.TopBlockedUAs {
		sb.WriteString(fmt.Sprintf("%10d %15s   %s\n",
			ua.Count, formatBytes(ua.Bytes), ua.UserAgent))
	}

	return sb.String()
}

// View
func (m Model) View() string {
	if m.loading {
		loadingText := fmt.Sprintf("%s\n\n%s  %s\n\nAnalyzing %d file(s)...\n\nPress q to quit",
			titleStyle.Render("QingCloud CDN Log Analyzer"),
			m.spinner.View(),
			"Parsing log files and computing statistics...",
			len(m.files))
		return lipgloss.NewStyle().
			Padding(2, 4).
			Render(loadingText)
	}

	// Render tabs
	var tabs []string
	for i, screen := range screens {
		if i == m.currentTab {
			tabs = append(tabs, activeTabStyle.Render(screen))
		} else {
			tabs = append(tabs, inactiveTabStyle.Render(screen))
		}
	}
	tabRow := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)

	// Render content
	content := m.viewports[m.currentTab].View()

	// Render footer
	footer := footerStyle.Render(" [ / ] Switch  |  ↑↓ Scroll  |  1-5 Jump  |  q Quit")

	// Combine all
	return lipgloss.JoinVertical(lipgloss.Left,
		tabRow,
		lipgloss.NewStyle().Padding(1, 0).Render(content),
		footer,
	)
}

// Expand file patterns
func expandFiles(patterns []string) ([]string, error) {
	var files []string
	for _, pattern := range patterns {
		// Check if it's a glob pattern
		if strings.Contains(pattern, "*") || strings.Contains(pattern, "?") {
			matches, err := filepath.Glob(pattern)
			if err != nil {
				return nil, err
			}
			files = append(files, matches...)
		} else {
			// It's a regular file path
			files = append(files, pattern)
		}
	}
	return files, nil
}

// DownloadInfo represents a log file download entry
type DownloadInfo struct {
	Date     string
	Size     int64
	URL      string
	Filename string
}

// Parse HTML file and extract download links
func parseHTMLDownloadLinks(htmlFile string) ([]DownloadInfo, error) {
	f, err := os.Open(htmlFile)
	if err != nil {
		return nil, fmt.Errorf("cannot open HTML file: %v", err)
	}
	defer f.Close()

	doc, err := html.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("cannot parse HTML: %v", err)
	}

	var downloads []DownloadInfo
	var traverse func(*html.Node)

	traverse = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "table" {
			// Found a table, look for tbody
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && c.Data == "tbody" {
					// Parse rows in tbody
					for row := c.FirstChild; row != nil; row = row.NextSibling {
						if row.Type == html.ElementNode && row.Data == "tr" {
							downloads = append(downloads, parseTableRow(row))
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			traverse(c)
		}
	}

	traverse(doc)
	return downloads, nil
}

// Parse a single table row
func parseTableRow(row *html.Node) DownloadInfo {
	var info DownloadInfo
	var colIndex int

	for cell := row.FirstChild; cell != nil; cell = cell.NextSibling {
		if cell.Type != html.ElementNode || cell.Data != "td" {
			continue
		}

		switch colIndex {
		case 0:
			info.Date = getCellText(cell)
		case 1:
			sizeStr := strings.TrimSpace(getCellText(cell))
			size, _ := strconv.ParseInt(sizeStr, 10, 64)
			info.Size = size
		case 2:
			info.URL = getDownloadLink(cell)
			info.Filename = extractFilename(info.URL)
		}
		colIndex++
	}

	return info
}

// Get text content from a cell
func getCellText(n *html.Node) string {
	var text string
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			text += c.Data
		} else if c.Type == html.ElementNode {
			text += getCellText(c)
		}
	}
	return strings.TrimSpace(text)
}

// Get download link from a cell
func getDownloadLink(n *html.Node) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "a" {
			for _, attr := range c.Attr {
				if attr.Key == "href" {
					return attr.Val
				}
			}
		}
	}
	return ""
}

// Extract filename from URL
func extractFilename(urlStr string) string {
	parsed, err := url.Parse(urlStr)
	if err != nil {
		return ""
	}
	return path.Base(parsed.Path)
}

// TimeRange represents a time filter range
type TimeRange struct {
	Date      string // YYYY-MM-DD
	StartTime string // HHMM (optional)
	EndTime   string // HHMM (optional)
}

// Pre-compiled regex for time range parsing
var timeRangeRegex = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})(?:-(\d{4})-(\d{4})|-(\d{4}))?$`)

// Parse time range parameter
func parseTimeRange(timeStr string) (*TimeRange, error) {
	if timeStr == "" {
		return nil, nil
	}

	matches := timeRangeRegex.FindStringSubmatch(timeStr)
	if matches == nil {
		return nil, fmt.Errorf("invalid time format: %s", timeStr)
	}

	year := matches[1]
	month, _ := strconv.Atoi(matches[2])
	day, _ := strconv.Atoi(matches[3])

	date := fmt.Sprintf("%s-%02d-%02d", year, month, day)

	tr := &TimeRange{Date: date}

	if matches[6] != "" {
		tr.StartTime = matches[6]
		tr.EndTime = matches[6]
	} else if matches[4] != "" && matches[5] != "" {
		tr.StartTime = matches[4]
		tr.EndTime = matches[5]
	}

	return tr, nil
}

// Check if a download entry matches the time range
func matchesTimeRange(info DownloadInfo, tr *TimeRange) bool {
	if tr == nil {
		return true // No filter, match all
	}

	// Extract date/time from filename
	// Filename format: 2026-06-16-2330-2359_cdn.example.com.log.gz
	filename := info.Filename
	if !strings.HasPrefix(filename, tr.Date) {
		return false
	}

	// If no time specified, match all for that date
	if tr.StartTime == "" {
		return true
	}

	// Extract time part from filename
	// After date, format is: -HHMM-HHMM_...
	timePart := strings.TrimPrefix(filename, tr.Date+"-")
	if timePart == filename {
		// No time part in filename
		return tr.StartTime == ""
	}

	// Parse time from filename (HHMM-HHMM)
	timeFields := strings.Split(timePart, "-")
	if len(timeFields) < 2 {
		return false
	}

	fileStartTime := timeFields[0]
	fileEndTime := strings.Split(timeFields[1], "_")[0] // Remove domain part

	// Check if ranges overlap
	return timeOverlap(fileStartTime, fileEndTime, tr.StartTime, tr.EndTime)
}

// Check if two time ranges overlap
func timeOverlap(start1, end1, start2, end2 string) bool {
	// Convert HHMM to comparable integers
	s1, _ := strconv.Atoi(start1)
	e1, _ := strconv.Atoi(end1)
	s2, _ := strconv.Atoi(start2)
	e2, _ := strconv.Atoi(end2)

	// Ranges overlap if one doesn't end before the other starts
	return s1 <= e2 && s2 <= e1
}

// Filter downloads by time range
func filterByTimeRange(downloads []DownloadInfo, tr *TimeRange) []DownloadInfo {
	if tr == nil {
		return downloads
	}

	var filtered []DownloadInfo
	for _, dl := range downloads {
		if matchesTimeRange(dl, tr) {
			filtered = append(filtered, dl)
		}
	}
	return filtered
}

// Get the latest date from downloads
func getLatestDate(downloads []DownloadInfo) string {
	var latestDate string
	for _, dl := range downloads {
		// Extract date from filename: 2026-06-16-2330-2359_cdn.xxx.log.gz
		filename := dl.Filename
		if len(filename) >= 10 {
			date := filename[:10] // YYYY-MM-DD
			if date > latestDate {
				latestDate = date
			}
		}
	}
	return latestDate
}

// Download a single file
func downloadFile(url, outputPath string, client *http.Client) error {
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("download failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: status %d", resp.StatusCode)
	}

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("cannot create file: %v", err)
	}
	defer f.Close()

	_, err = io.Copy(f, resp.Body)
	return err
}

// Decompress gz file
func decompressGz(gzPath, outputPath string) error {
	gzFile, err := os.Open(gzPath)
	if err != nil {
		return err
	}
	defer gzFile.Close()

	gzReader, err := gzip.NewReader(gzFile)
	if err != nil {
		return err
	}
	defer gzReader.Close()

	outFile, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	_, err = io.Copy(outFile, gzReader)
	return err
}

// Download progress tracker
type DownloadProgress struct {
	Total     int
	Completed int
	Failed    int
	mu        sync.Mutex
}

func (p *DownloadProgress) IncrementCompleted(filename string) {
	p.mu.Lock()
	p.Completed++
	fmt.Printf("\r[%d/%d] ✓ %s", p.Completed, p.Total, filename)
	p.mu.Unlock()
}

func (p *DownloadProgress) IncrementFailed(filename string, err error) {
	p.mu.Lock()
	p.Failed++
	fmt.Printf("\r[%d/%d] ✗ %s: %v\n", p.Completed+1, p.Total, filename, err)
	p.mu.Unlock()
}

func (p *DownloadProgress) GetStatus() (int, int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Total, p.Completed, p.Failed
}

// FileManager tracks files for cleanup on interrupt
type FileManager struct {
	// Files currently being processed (not yet completed)
	pendingGzFiles  map[string]bool
	pendingLogFiles map[string]bool
	// All files handled during this session (for final cleanup)
	allGzFiles  map[string]bool
	allLogFiles map[string]bool
	mu          sync.Mutex
}

func (fm *FileManager) AddPendingGz(gzPath, logPath string) {
	fm.mu.Lock()
	fm.pendingGzFiles[gzPath] = true
	if logPath != "" {
		fm.pendingLogFiles[logPath] = true
	}
	fm.allGzFiles[gzPath] = true
	if logPath != "" {
		fm.allLogFiles[logPath] = true
	}
	fm.mu.Unlock()
}

func (fm *FileManager) MarkGzCompleted(gzPath string) {
	fm.mu.Lock()
	delete(fm.pendingGzFiles, gzPath)
	fm.mu.Unlock()
}

func (fm *FileManager) MarkLogCompleted(logPath string) {
	fm.mu.Lock()
	delete(fm.pendingLogFiles, logPath)
	fm.mu.Unlock()
}

func (fm *FileManager) Cleanup() {
	fm.mu.Lock()
	gzFiles := make([]string, 0, len(fm.pendingGzFiles))
	for path := range fm.pendingGzFiles {
		gzFiles = append(gzFiles, path)
	}
	logFiles := make([]string, 0, len(fm.pendingLogFiles))
	for path := range fm.pendingLogFiles {
		logFiles = append(logFiles, path)
	}
	// Also get all gz files if in decompress mode
	allGz := make([]string, 0, len(fm.allGzFiles))
	for path := range fm.allGzFiles {
		allGz = append(allGz, path)
	}
	fm.mu.Unlock()

	fmt.Printf("\nCleaning up incomplete files...\n")

	// Clean pending files (in progress)
	for _, path := range gzFiles {
		os.Remove(path)
		fmt.Printf("  Removed: %s\n", filepath.Base(path))
	}
	for _, path := range logFiles {
		os.Remove(path)
		fmt.Printf("  Removed: %s\n", filepath.Base(path))
	}

	// Clean all gz files handled this session
	for _, path := range allGz {
		os.Remove(path)
	}
}

// Download all files with progress display and cleanup on interrupt
func downloadAllFiles(downloads []DownloadInfo, outputDir string, decompress bool, maxConcurrent int) error {
	// Create output directory
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("cannot create output directory: %v", err)
	}

	// Create HTTP client with timeout
	client := &http.Client{
		Timeout: 60 * time.Second,
	}

	progress := &DownloadProgress{
		Total: len(downloads),
	}

	fileManager := &FileManager{
		pendingGzFiles:  make(map[string]bool),
		pendingLogFiles: make(map[string]bool),
		allGzFiles:      make(map[string]bool),
		allLogFiles:     make(map[string]bool),
	}

	// Setup signal handler for Ctrl+C
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	doneChan := make(chan struct{})

	go func() {
		select {
		case sig := <-sigChan:
			fmt.Printf("\n\nReceived signal: %v\n", sig)
			fileManager.Cleanup()
			os.Exit(1)
		case <-doneChan:
			signal.Stop(sigChan)
			return
		}
	}()

	sem := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup

	fmt.Printf("Starting download of %d files...\n", len(downloads))

	for _, dl := range downloads {
		wg.Add(1)
		go func(info DownloadInfo) {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			gzPath := filepath.Join(outputDir, info.Filename)
			logPath := ""
			if decompress {
				logPath = filepath.Join(outputDir, strings.TrimSuffix(info.Filename, ".gz"))
			}
			fileManager.AddPendingGz(gzPath, logPath)

			err := downloadFile(info.URL, gzPath, client)
			if err != nil {
				fileManager.MarkGzCompleted(gzPath)
				if logPath != "" {
					fileManager.MarkLogCompleted(logPath)
				}
				os.Remove(gzPath)
				progress.IncrementFailed(info.Filename, err)
				return
			}

			if decompress {
				err = decompressGz(gzPath, logPath)
				if err != nil {
					fileManager.MarkGzCompleted(gzPath)
					fileManager.MarkLogCompleted(logPath)
					os.Remove(gzPath)
					os.Remove(logPath)
					progress.IncrementFailed(info.Filename, fmt.Errorf("decompress: %v", err))
					return
				}

				os.Remove(gzPath)
				fileManager.MarkGzCompleted(gzPath)
				fileManager.MarkLogCompleted(logPath)
			} else {
				fileManager.MarkGzCompleted(gzPath)
			}

			progress.IncrementCompleted(info.Filename)
		}(dl)
	}

	wg.Wait()
	close(doneChan)

	// Final cleanup of gz files handled this session
	fileManager.mu.Lock()
	for path := range fileManager.allGzFiles {
		os.Remove(path)
	}
	fileManager.mu.Unlock()

	total, completed, failed := progress.GetStatus()
	fmt.Printf("\nDownload complete: %d/%d succeeded, %d failed\n", completed, total, failed)

	return nil
}

// Run download command
func runDownloadCommand(htmlFile, outputDir string, decompress bool, maxConcurrent int, timeStr string) error {
	fmt.Printf("Parsing HTML file: %s\n", htmlFile)

	downloads, err := parseHTMLDownloadLinks(htmlFile)
	if err != nil {
		return err
	}

	if len(downloads) == 0 {
		return fmt.Errorf("no download links found in HTML file")
	}

	// Parse time range filter
	tr, err := parseTimeRange(timeStr)
	if err != nil {
		return err
	}

	// If no time range specified, default to latest day
	if tr == nil {
		latestDate := getLatestDate(downloads)
		if latestDate != "" {
			fmt.Printf("No time filter specified, downloading latest day: %s\n", latestDate)
			tr = &TimeRange{Date: latestDate}
			downloads = filterByTimeRange(downloads, tr)
		}
	} else {
		fmt.Printf("Time filter: %s\n", timeStr)
		downloads = filterByTimeRange(downloads, tr)
	}

	if len(downloads) == 0 {
		return fmt.Errorf("no log files match the specified time range")
	}

	// Calculate total size
	var totalSize int64
	for _, dl := range downloads {
		totalSize += dl.Size
	}

	fmt.Printf("Found %d log files, total size: %s\n", len(downloads), formatBytes(totalSize))
	fmt.Printf("Output directory: %s\n", outputDir)
	fmt.Printf("Decompress: %v\n", decompress)
	fmt.Printf("Max concurrent downloads: %d\n\n", maxConcurrent)

	return downloadAllFiles(downloads, outputDir, decompress, maxConcurrent)
}

func main() {
	// Subcommand: download
	downloadCmd := flag.NewFlagSet("download", flag.ExitOnError)
	htmlFile := downloadCmd.String("html", "", "HTML file containing CDN log download table")
	outputDir := downloadCmd.String("output", "logs", "Output directory for downloaded files")
	noDecompress := downloadCmd.Bool("no-decompress", false, "Keep .gz files without decompressing")
	maxConcurrent := downloadCmd.Int("concurrent", 5, "Maximum concurrent downloads")
	timeRange := downloadCmd.String("time", "", "Time range filter (YYYY-MM-DD, YYYY-MM-DD-HHMM, or YYYY-MM-DD-HHMM-HHMM)")

	// Subcommand: analyze (default)
	analyzeCmd := flag.NewFlagSet("analyze", flag.ExitOnError)
	topN := analyzeCmd.Int("n", 100, "Number of top items to display")

	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "download":
		downloadCmd.Parse(os.Args[2:])
		if *htmlFile == "" {
			fmt.Println("Error: -html parameter is required")
			downloadCmd.Usage()
			os.Exit(1)
		}
		decompress := !*noDecompress
		if err := runDownloadCommand(*htmlFile, *outputDir, decompress, *maxConcurrent, *timeRange); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}

	case "analyze":
		analyzeCmd.Parse(os.Args[2:])
		files := analyzeCmd.Args()
		if len(files) == 0 {
			fmt.Println("Usage: qingcloud-cdnlog-analyzer analyze [-n N] <files...>")
			fmt.Println("  files: one or more log files or glob patterns (e.g., *.log)")
			fmt.Println("  -n:    number of top items to display (default: 100)")
			os.Exit(1)
		}

		// Expand file patterns
		expandedFiles, err := expandFiles(files)
		if err != nil {
			fmt.Printf("Error expanding file patterns: %v\n", err)
			os.Exit(1)
		}

		if len(expandedFiles) == 0 {
			fmt.Println("No files found matching the specified patterns")
			os.Exit(1)
		}

		// Run TUI
		p := tea.NewProgram(
			initialModel(expandedFiles, *topN),
			tea.WithAltScreen(),
		)
		if _, err := p.Run(); err != nil {
			fmt.Printf("Error: %v\n", err)
			os.Exit(1)
		}

	default:
		// Legacy mode: if first arg looks like a file, treat as analyze
		if _, err := os.Stat(os.Args[1]); err == nil {
			topN := flag.Int("n", 100, "Number of top items to display")
			flag.Parse()

			files := flag.Args()
			if len(files) == 0 {
				printUsage()
				os.Exit(1)
			}

			expandedFiles, err := expandFiles(files)
			if err != nil {
				fmt.Printf("Error expanding file patterns: %v\n", err)
				os.Exit(1)
			}

			if len(expandedFiles) == 0 {
				fmt.Println("No files found matching the specified patterns")
				os.Exit(1)
			}

			p := tea.NewProgram(
				initialModel(expandedFiles, *topN),
				tea.WithAltScreen(),
			)
			if _, err := p.Run(); err != nil {
				fmt.Printf("Error: %v\n", err)
				os.Exit(1)
			}
		} else {
			printUsage()
			os.Exit(1)
		}
	}
}

func printUsage() {
	fmt.Println("QingCloud CDN Log Analyzer")
	fmt.Println()
	fmt.Println("Usage:")
	fmt.Println("  qingcloud-cdnlog-analyzer <command> [options]")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  analyze  Analyze CDN log files (interactive TUI)")
	fmt.Println("  download Batch download CDN log files from HTML")
	fmt.Println()
	fmt.Println("Analyze options:")
	fmt.Println("  -n N     Number of top items to display (default: 100)")
	fmt.Println("  files    Log files to analyze (*.log or glob patterns)")
	fmt.Println()
	fmt.Println("Download options:")
	fmt.Println("  -html FILE      HTML file containing download table (required)")
	fmt.Println("  -output DIR     Output directory (default: logs)")
	fmt.Println("  -no-decompress  Keep .gz files without decompressing")
	fmt.Println("  -concurrent N   Max concurrent downloads (default: 5)")
	fmt.Println("  -time RANGE     Time range filter (see below)")
	fmt.Println()
	fmt.Println("Time range formats:")
	fmt.Println("  YYYY-MM-DD            Download all logs for that day")
	fmt.Println("  YYYY-MM-DD-HHMM       Download logs for specific time point")
	fmt.Println("  YYYY-MM-DD-HHMM-HHMM  Download logs within time range")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  -time 2026-06-16                # All logs on June 16")
	fmt.Println("  -time 2026-06-16-2230           # Logs at 22:30")
	fmt.Println("  -time 2026-06-16-2000-2300      # Logs from 20:00 to 23:00")
	fmt.Println()
	fmt.Println("How to get table.html:")
	fmt.Println("  1. Log in to QingCloud console (https://console.qingcloud.com)")
	fmt.Println("  2. Go to CDN service -> Log download page")
	fmt.Println("  3. View the log list table in browser")
	fmt.Println("  4. Right-click on the table -> Inspect element")
	fmt.Println("  5. Copy the <table> HTML element (including <tbody>)")
	fmt.Println("  6. Save it to a file (e.g., table.html)")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  qingcloud-cdnlog-analyzer analyze -n 50 *.log")
	fmt.Println("  qingcloud-cdnlog-analyzer analyze logs/*.log")
	fmt.Println("  qingcloud-cdnlog-analyzer download -html table.html")
	fmt.Println("  qingcloud-cdnlog-analyzer download -html table.html -time 2026-06-16")
	fmt.Println("  qingcloud-cdnlog-analyzer download -html table.html -time 2026-06-16-2030-2259")
}