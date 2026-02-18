package client

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"pingpong/internal/shared/protocol"
)

type messageKind string

const (
	messageKindChat   messageKind = "chat"
	messageKindSystem messageKind = "system"
	messageKindError  messageKind = "error"
)

type connectionState string

const (
	connectionConnected    connectionState = "connected"
	connectionReconnecting connectionState = "reconnecting"
	connectionDisconnected connectionState = "disconnected"
)

type focusPane string

const (
	focusRooms focusPane = "rooms"
	focusChat  focusPane = "chat"
	focusInput focusPane = "input"
)

type statusLevel string

const (
	statusInfo    statusLevel = "info"
	statusSuccess statusLevel = "success"
	statusWarning statusLevel = "warning"
	statusError   statusLevel = "error"
)

type messageLine struct {
	Timestamp string
	Time      time.Time
	Sender    string
	Body      string
	Kind      messageKind
}

type StatusMessage struct {
	Level     statusLevel
	Text      string
	ExpiresAt time.Time
}

type UITheme struct {
	Border       lipgloss.Color
	Muted        lipgloss.Color
	Accent       lipgloss.Color
	Success      lipgloss.Color
	Warning      lipgloss.Color
	Error        lipgloss.Color
	System       lipgloss.Color
	InputBg      lipgloss.Color
	ActiveBorder lipgloss.Color
}

type model struct {
	cfg Config
	ws  *SocketClient

	events chan wsEvent

	width  int
	height int

	nick        string
	currentRoom string
	rooms       []string
	messages    map[string][]messageLine
	input       string
	status      StatusMessage

	connectionState connectionState
	focusedPane     focusPane
	scrollOffset    int
	showHelp        bool

	commandSuggestions []string
	suggestionIndex    int
	theme              UITheme
	unreadBelow        int
}

type wsEventMsg struct {
	event wsEvent
}

type reconnectResultMsg struct {
	err error
}

func NewModel(cfg Config, ws *SocketClient) *model {
	rooms := []string{cfg.Room}
	return &model{
		cfg:                cfg,
		ws:                 ws,
		nick:               cfg.Nickname,
		currentRoom:        cfg.Room,
		rooms:              rooms,
		messages:           map[string][]messageLine{cfg.Room: {}},
		status:             StatusMessage{Level: statusInfo, Text: "Connecting..."},
		connectionState:    connectionReconnecting,
		focusedPane:        focusInput,
		suggestionIndex:    -1,
		commandSuggestions: nil,
		unreadBelow:        0,
		theme: UITheme{
			Border:       lipgloss.Color("240"),
			Muted:        lipgloss.Color("244"),
			Accent:       lipgloss.Color("45"),
			Success:      lipgloss.Color("42"),
			Warning:      lipgloss.Color("214"),
			Error:        lipgloss.Color("196"),
			System:       lipgloss.Color("111"),
			InputBg:      lipgloss.Color("236"),
			ActiveBorder: lipgloss.Color("45"),
		},
	}
}

func (m *model) Init() tea.Cmd {
	if err := m.connect(); err != nil {
		return func() tea.Msg { return wsEventMsg{event: wsEvent{Err: err}} }
	}
	return waitForEvent(m.events)
}

func waitForEvent(events <-chan wsEvent) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-events
		if !ok {
			return wsEventMsg{event: wsEvent{Err: fmt.Errorf("server disconnected")}}
		}
		return wsEventMsg{event: e}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case reconnectResultMsg:
		if msg.err != nil {
			m.connectionState = connectionDisconnected
			m.setStatus(statusError, "reconnect failed: "+msg.err.Error(), 0)
			return m, nil
		}
		m.connectionState = connectionConnected
		m.setStatus(statusSuccess, "reconnected", 3*time.Second)
		return m, waitForEvent(m.events)
	case wsEventMsg:
		if msg.event.Err != nil {
			m.connectionState = connectionDisconnected
			m.setStatus(statusWarning, "offline - press Ctrl+R to reconnect", 0)
			return m, nil
		}
		m.connectionState = connectionConnected
		m.applyEnvelope(msg.event.Envelope)
		return m, waitForEvent(m.events)
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			_ = m.ws.Close()
			return m, tea.Quit
		case "ctrl+r":
			m.connectionState = connectionReconnecting
			m.setStatus(statusInfo, "attempting reconnect...", 0)
			return m, reconnectCmd(m)
		case "ctrl+f":
			m.cycleFocus()
			return m, nil
		case "ctrl+n":
			m.switchAdjacentRoom(1)
			return m, nil
		case "ctrl+p":
			m.switchAdjacentRoom(-1)
			return m, nil
		case "?":
			m.showHelp = !m.showHelp
			return m, nil
		case "enter":
			line := strings.TrimSpace(m.input)
			m.input = ""
			m.resetSuggestions()
			if line == "" {
				return m, nil
			}
			if strings.HasPrefix(line, "/") {
				return m, m.handleCommand(line)
			}
			err := m.ws.Send(protocol.Envelope{Type: protocol.TypeChat, Body: line})
			if err != nil {
				m.setStatus(statusError, "send failed: "+err.Error(), 0)
				return m, nil
			}
			m.setStatus(statusSuccess, "message sent", 2*time.Second)
			return m, nil
		case "backspace":
			if len(m.input) > 0 {
				m.input = m.input[:len(m.input)-1]
				m.updateSuggestions()
			}
			return m, nil
		case "tab":
			if m.tryAutocomplete() {
				return m, nil
			}
			m.switchAdjacentRoom(1)
			return m, nil
		case "up":
			m.scrollOffset++
			return m, nil
		case "down":
			if m.scrollOffset > 0 {
				m.scrollOffset--
				if m.scrollOffset == 0 {
					m.unreadBelow = 0
				}
			}
			return m, nil
		case "pgup":
			m.scrollOffset += 8
			return m, nil
		case "pgdown":
			if m.scrollOffset >= 8 {
				m.scrollOffset -= 8
			} else {
				m.scrollOffset = 0
				m.unreadBelow = 0
			}
			return m, nil
		case "end":
			m.scrollOffset = 0
			m.unreadBelow = 0
			return m, nil
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				m.input += msg.String()
				m.updateSuggestions()
			}
			return m, nil
		}
	}
	return m, nil
}

func reconnectCmd(m *model) tea.Cmd {
	return func() tea.Msg {
		return reconnectResultMsg{err: m.connect()}
	}
}

func (m *model) connect() error {
	_ = m.ws.Close()
	if err := m.ws.Connect(m.cfg.WSURL()); err != nil {
		return err
	}
	m.events = make(chan wsEvent, 32)
	go m.ws.ReadLoop(m.events)
	_ = m.ws.Send(protocol.Envelope{Type: protocol.TypeRooms})
	_ = m.ws.Send(protocol.Envelope{Type: protocol.TypeSwitchRoom, Room: m.currentRoom})
	m.connectionState = connectionConnected
	m.setStatus(statusSuccess, "connected", 2*time.Second)
	return nil
}

func (m *model) handleCommand(line string) tea.Cmd {
	cmd := ParseCommand(line)
	if !cmd.IsValid {
		m.setStatus(statusError, cmd.ErrorHint, 0)
		return nil
	}

	switch cmd.Kind {
	case CommandJoin:
		m.switchRoom(cmd.Arg)
	case CommandRooms:
		if err := m.ws.Send(protocol.Envelope{Type: protocol.TypeRooms}); err != nil {
			m.setStatus(statusError, "failed to request rooms: "+err.Error(), 0)
			return nil
		}
		m.setStatus(statusInfo, "requesting rooms...", 2*time.Second)
	case CommandNick:
		if err := m.ws.Send(protocol.Envelope{Type: protocol.TypeNick, Sender: cmd.Arg}); err != nil {
			m.setStatus(statusError, "failed to change nick: "+err.Error(), 0)
			return nil
		}
		m.nick = cmd.Arg
		m.setStatus(statusSuccess, "nickname changed to "+cmd.Arg, 3*time.Second)
	case CommandHelp:
		m.showHelp = true
		m.setStatus(statusInfo, "help opened", 2*time.Second)
	case CommandQuit:
		_ = m.ws.Close()
		return tea.Quit
	default:
		m.setStatus(statusError, "unknown command; try /help", 0)
	}
	return nil
}

func (m *model) switchRoom(room string) {
	if err := m.ws.Send(protocol.Envelope{Type: protocol.TypeSwitchRoom, Room: room}); err != nil {
		m.setStatus(statusError, "failed to switch room: "+err.Error(), 0)
		return
	}
	m.currentRoom = room
	m.ensureRoom(room)
	m.scrollOffset = 0
	m.unreadBelow = 0
	m.setStatus(statusSuccess, "switched to room "+room, 2*time.Second)
}

func (m *model) switchAdjacentRoom(direction int) {
	if len(m.rooms) == 0 {
		return
	}
	idx := 0
	for i, room := range m.rooms {
		if room == m.currentRoom {
			idx = i
			break
		}
	}
	next := (idx + direction + len(m.rooms)) % len(m.rooms)
	m.switchRoom(m.rooms[next])
}

func (m *model) applyEnvelope(env protocol.Envelope) {
	switch env.Type {
	case protocol.TypeRooms:
		m.applyRooms(env)
		m.setStatus(statusInfo, "room list updated", 2*time.Second)
	case protocol.TypeError:
		m.addMessage(env, messageKindError)
		m.setStatus(statusError, env.Body, 0)
	case protocol.TypeSystem:
		m.addMessage(env, messageKindSystem)
	case protocol.TypeChat:
		m.addMessage(env, messageKindChat)
	}
}

func (m *model) addMessage(env protocol.Envelope, kind messageKind) {
	room := env.Room
	if room == "" {
		room = m.currentRoom
	}
	m.ensureRoom(room)
	m.messages[room] = append(m.messages[room], messageLine{
		Timestamp: formatTime(env.TS),
		Time:      parseTimestamp(env.TS),
		Sender:    defaultSender(env.Sender),
		Body:      env.Body,
		Kind:      kind,
	})
	if len(m.messages[room]) > 500 {
		m.messages[room] = m.messages[room][len(m.messages[room])-500:]
	}
	if room == m.currentRoom && m.scrollOffset > 0 {
		m.unreadBelow++
		return
	}
	if room == m.currentRoom {
		m.scrollOffset = 0
		m.unreadBelow = 0
	}
}

func (m *model) applyRooms(env protocol.Envelope) {
	raw, ok := env.Meta["rooms"]
	if !ok {
		return
	}
	items, ok := raw.([]any)
	if !ok {
		return
	}
	rooms := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if ok {
			rooms = append(rooms, s)
			m.ensureRoom(s)
		}
	}
	if len(rooms) == 0 {
		return
	}
	sort.Strings(rooms)
	m.rooms = rooms
}

func (m *model) ensureRoom(room string) {
	if _, ok := m.messages[room]; !ok {
		m.messages[room] = []messageLine{}
	}
	for _, r := range m.rooms {
		if r == room {
			return
		}
	}
	m.rooms = append(m.rooms, room)
	sort.Strings(m.rooms)
}

func (m *model) setStatus(level statusLevel, text string, ttl time.Duration) {
	s := StatusMessage{Level: level, Text: text}
	if ttl > 0 {
		s.ExpiresAt = time.Now().Add(ttl)
	}
	m.status = s
}

func (m *model) activeStatus() StatusMessage {
	if m.status.Text == "" {
		return m.status
	}
	if !m.status.ExpiresAt.IsZero() && time.Now().After(m.status.ExpiresAt) {
		return StatusMessage{}
	}
	return m.status
}

func (m *model) cycleFocus() {
	switch m.focusedPane {
	case focusRooms:
		m.focusedPane = focusChat
	case focusChat:
		m.focusedPane = focusInput
	default:
		m.focusedPane = focusRooms
	}
}

func (m *model) updateSuggestions() {
	trimmed := strings.TrimSpace(m.input)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, " ") {
		m.resetSuggestions()
		return
	}
	m.commandSuggestions = SuggestCommands(trimmed)
	m.suggestionIndex = -1
}

func (m *model) tryAutocomplete() bool {
	trimmed := strings.TrimSpace(m.input)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, " ") {
		return false
	}
	if len(m.commandSuggestions) == 0 {
		m.commandSuggestions = SuggestCommands(trimmed)
	}
	if len(m.commandSuggestions) == 0 {
		return false
	}
	m.suggestionIndex = (m.suggestionIndex + 1) % len(m.commandSuggestions)
	m.input = m.commandSuggestions[m.suggestionIndex] + " "
	return true
}

func (m *model) resetSuggestions() {
	m.commandSuggestions = nil
	m.suggestionIndex = -1
}

func (m *model) View() string {
	if m.width == 0 || m.height == 0 {
		return "loading..."
	}

	header := m.renderHeader(m.width)
	banner := m.renderConnectionBanner(m.width)
	panes := m.renderPanes(m.width, m.height)
	status := m.renderStatusBar(m.width)
	input := m.renderInput(m.width)
	footer := m.renderFooterHelp(m.width)

	sections := []string{header}
	if banner != "" {
		sections = append(sections, banner)
	}
	sections = append(sections, panes, status, input, footer)

	if m.showHelp {
		sections = append(sections, m.renderHelpPanel(m.width))
	}
	return strings.Join(sections, "\n")
}

func (m *model) renderHeader(width int) string {
	chip := lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(m.theme.Accent).Render("@" + m.nick)
	room := lipgloss.NewStyle().Padding(0, 1).Foreground(m.theme.System).Render("#" + m.currentRoom)
	conn := m.renderConnChip()
	line := lipgloss.JoinHorizontal(lipgloss.Left, chip, room, conn)
	return lipgloss.NewStyle().Width(width).Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(m.theme.Border).Render(line)
}

func (m *model) renderConnChip() string {
	text := "ONLINE"
	color := m.theme.Success
	if m.connectionState == connectionReconnecting {
		text = "RETRYING"
		color = m.theme.Warning
	}
	if m.connectionState == connectionDisconnected {
		text = "OFFLINE"
		color = m.theme.Error
	}
	return lipgloss.NewStyle().Padding(0, 1).Foreground(color).Bold(true).Render(text)
}

func (m *model) renderConnectionBanner(width int) string {
	if m.connectionState == connectionConnected {
		return ""
	}
	text := "Disconnected. Press Ctrl+R to retry."
	if m.connectionState == connectionReconnecting {
		text = "Reconnecting..."
	}
	return lipgloss.NewStyle().Width(width).Padding(0, 1).Foreground(m.theme.Warning).Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.Warning).Render(text)
}

func (m *model) renderPanes(width, height int) string {
	leftWidth := max(24, width/4)
	rightWidth := width - leftWidth - 3
	contentHeight := height - 9
	if m.showHelp {
		contentHeight -= 6
	}
	if contentHeight < 6 {
		contentHeight = 6
	}

	roomPane := m.renderRooms(leftWidth, contentHeight)
	chatPane := m.renderChat(rightWidth, contentHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, roomPane, " ", chatPane)
}

func (m *model) renderRooms(width, height int) string {
	title := lipgloss.NewStyle().Bold(true).Render("Rooms")
	b := strings.Builder{}
	b.WriteString(title + "\n")
	for _, room := range m.rooms {
		marker := " "
		if room == m.currentRoom {
			marker = "*"
		}
		b.WriteString(fmt.Sprintf("%s %s\n", marker, room))
	}
	if len(m.rooms) == 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(m.theme.Muted).Render("No rooms yet") + "\n")
	}
	style := lipgloss.NewStyle().Width(width).Height(height).Border(lipgloss.RoundedBorder()).Padding(0, 1).BorderForeground(m.theme.Border)
	if m.focusedPane == focusRooms {
		style = style.BorderForeground(m.theme.ActiveBorder)
	}
	return style.Render(b.String())
}

func (m *model) renderChat(width, height int) string {
	lines := m.messages[m.currentRoom]
	contentWidth := max(10, width-4)
	rendered := m.buildMessageLines(lines, contentWidth)
	contentHeight := max(1, height-2)
	messageSlots := max(1, contentHeight-1)
	maxOffset := max(0, len(rendered)-messageSlots)
	offset := m.scrollOffset
	if offset > maxOffset {
		offset = maxOffset
	}
	end := len(rendered) - offset
	if end < 0 {
		end = 0
	}
	start := end - messageSlots
	if start < 0 {
		start = 0
	}
	visible := rendered[start:end]

	b := strings.Builder{}
	headerParts := []string{lipgloss.NewStyle().Bold(true).Render("Room: " + m.currentRoom)}
	if offset > 0 {
		headerParts = append(headerParts, lipgloss.NewStyle().Foreground(m.theme.Warning).Render(fmt.Sprintf("Scrolled up %d", offset)))
	}
	if m.unreadBelow > 0 {
		headerParts = append(headerParts, lipgloss.NewStyle().Foreground(m.theme.Accent).Render(fmt.Sprintf("New messages %d", m.unreadBelow)))
	}
	b.WriteString(strings.Join(headerParts, " • ") + "\n")
	if len(rendered) == 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(m.theme.Muted).Render("No messages yet") + "\n")
	}
	for _, renderedLine := range visible {
		b.WriteString(renderedLine + "\n")
	}
	style := lipgloss.NewStyle().Width(width).Height(height).Border(lipgloss.RoundedBorder()).Padding(0, 1).BorderForeground(m.theme.Border)
	if m.focusedPane == focusChat {
		style = style.BorderForeground(m.theme.ActiveBorder)
	}
	return style.Render(b.String())
}

func (m *model) renderStatusBar(width int) string {
	status := m.activeStatus()
	if status.Text == "" {
		return ""
	}
	color := m.theme.Muted
	switch status.Level {
	case statusSuccess:
		color = m.theme.Success
	case statusWarning:
		color = m.theme.Warning
	case statusError:
		color = m.theme.Error
	case statusInfo:
		color = m.theme.Muted
	}
	return lipgloss.NewStyle().Width(width).Padding(0, 1).Foreground(color).Border(lipgloss.NormalBorder(), false, false, true, false).BorderForeground(m.theme.Border).Render(status.Text)
}

func (m *model) renderInput(width int) string {
	input := m.input
	if input == "" {
		input = lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Type message or /help")
	}
	style := lipgloss.NewStyle().Width(width).Padding(0, 1).Background(m.theme.InputBg).Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.Border)
	if m.focusedPane == focusInput {
		style = style.BorderForeground(m.theme.ActiveBorder)
	}
	return style.Render(fmt.Sprintf("[%s@%s] > %s", m.nick, m.currentRoom, input))
}

func (m *model) renderFooterHelp(width int) string {
	help := "Tab autocomplete/next room | Ctrl+N/Ctrl+P rooms | Up/Down scroll | Ctrl+F focus | ? help | Ctrl+R reconnect | Ctrl+C quit"
	if len(m.commandSuggestions) > 0 {
		help += " | suggestions: " + strings.Join(m.commandSuggestions, ", ")
	}
	return lipgloss.NewStyle().Width(width).Padding(0, 1).Foreground(m.theme.Muted).Render(help)
}

func (m *model) renderHelpPanel(width int) string {
	usages := CommandUsageList()
	b := strings.Builder{}
	b.WriteString("Commands\n")
	for _, usage := range usages {
		b.WriteString("  " + usage + "\n")
	}
	b.WriteString("\nHotkeys\n")
	b.WriteString("  Ctrl+N/Ctrl+P: switch room\n")
	b.WriteString("  Up/Down/PgUp/PgDn/End: chat scroll\n")
	b.WriteString("  Ctrl+F: cycle pane focus\n")
	b.WriteString("  Ctrl+R: reconnect\n")
	b.WriteString("  ?: toggle this panel\n")
	style := lipgloss.NewStyle().Width(width).Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.Border).Padding(0, 1)
	return style.Render(b.String())
}

func (m *model) buildMessageLines(lines []messageLine, width int) []string {
	if len(lines) == 0 {
		return nil
	}
	const groupWindow = 2 * time.Minute
	output := make([]string, 0, len(lines)*2)
	for i, line := range lines {
		showPrefix := true
		if line.Kind == messageKindChat && i > 0 {
			prev := lines[i-1]
			if prev.Kind == messageKindChat && prev.Sender == line.Sender {
				delta := line.Time.Sub(prev.Time)
				if delta >= 0 && delta <= groupWindow {
					showPrefix = false
				}
			}
		}
		if showPrefix && len(output) > 0 {
			output = append(output, "")
		}

		timeStyle := lipgloss.NewStyle().Foreground(m.theme.Muted)
		senderStyle := lipgloss.NewStyle().Bold(true)
		bodyStyle := lipgloss.NewStyle()
		switch line.Kind {
		case messageKindSystem:
			senderStyle = senderStyle.Foreground(m.theme.System)
			bodyStyle = bodyStyle.Foreground(m.theme.System)
		case messageKindError:
			senderStyle = senderStyle.Foreground(m.theme.Error)
			bodyStyle = bodyStyle.Foreground(m.theme.Error)
		default:
			senderStyle = senderStyle.Foreground(m.theme.Accent)
		}

		prefixPlain := fmt.Sprintf("[%s] %s: ", line.Timestamp, line.Sender)
		prefixWidth := lipgloss.Width(prefixPlain)
		useCompact := false
		if width < prefixWidth+8 {
			useCompact = true
			prefixPlain = fmt.Sprintf("%s: ", line.Sender)
			prefixWidth = lipgloss.Width(prefixPlain)
		}
		bodyWidth := width - prefixWidth
		if bodyWidth < 8 {
			bodyWidth = width
		}

		bodyLines := wrapText(line.Body, bodyWidth)
		if len(bodyLines) == 0 {
			bodyLines = []string{""}
		}
		indent := strings.Repeat(" ", prefixWidth)
		for j, bodyLine := range bodyLines {
			if j == 0 && showPrefix {
				prefixRendered := timeStyle.Render("["+line.Timestamp+"]") + " " + senderStyle.Render(line.Sender+":") + " "
				if useCompact {
					prefixRendered = senderStyle.Render(line.Sender+":") + " "
				}
				output = append(output, prefixRendered+bodyStyle.Render(bodyLine))
				continue
			}
			output = append(output, indent+bodyStyle.Render(bodyLine))
		}
	}
	return output
}

func wrapText(text string, width int) []string {
	if width <= 0 {
		return []string{text}
	}

	sections := strings.Split(text, "\n")
	lines := make([]string, 0, len(sections))
	for _, section := range sections {
		words := strings.Fields(section)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		line := words[0]
		for _, word := range words[1:] {
			if lipgloss.Width(line)+1+lipgloss.Width(word) > width {
				lines = append(lines, line)
				line = word
				continue
			}
			line = line + " " + word
		}
		lines = append(lines, line)
	}
	return lines
}

func formatTime(ts string) string {
	return parseTimestamp(ts).Format("15:04:05")
}

func parseTimestamp(ts string) time.Time {
	if ts == "" {
		return time.Now()
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Now()
	}
	return t.Local()
}

func defaultSender(sender string) string {
	if sender == "" {
		return "system"
	}
	return sender
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
