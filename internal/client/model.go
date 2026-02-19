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

type appPhase string

const (
	phasePreJoin appPhase = "prejoin"
	phaseChat    appPhase = "chat"
)

type prejoinField string

const (
	prejoinFieldNick prejoinField = "nick"
	prejoinFieldRoom prejoinField = "room"
)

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

const pingPongASCIIArt = `
██████╗ ██╗███╗   ██╗ ██████╗ ██████╗  ██████╗ ███╗   ██╗ ██████╗ 
██╔══██╗██║████╗  ██║██╔════╝ ██╔══██╗██╔═══██╗████╗  ██║██╔════╝ 
██████╔╝██║██╔██╗ ██║██║  ███╗██████╔╝██║   ██║██╔██╗ ██║██║  ███╗
██╔═══╝ ██║██║╚██╗██║██║   ██║██╔═══╝ ██║   ██║██║╚██╗██║██║   ██║
██║     ██║██║ ╚████║╚██████╔╝██║     ╚██████╔╝██║ ╚████║╚██████╔╝
╚═╝     ╚═╝╚═╝  ╚═══╝ ╚═════╝ ╚═╝      ╚═════╝ ╚═╝  ╚═══╝ ╚═════╝ 
`

type model struct {
	cfg Config
	ws  *SocketClient

	events chan wsEvent

	width  int
	height int

	nick         string
	currentRoom  string
	rooms        []string
	messages     map[string][]messageLine
	input        string
	inputCursor  int
	inputOffset  int
	inputHistory []string
	historyIndex int
	historyTemp  string
	status       StatusMessage

	connectionState connectionState
	focusedPane     focusPane
	scrollOffset    int
	showHelp        bool

	commandSuggestions []string
	suggestionIndex    int
	theme              UITheme
	unreadBelow        int
	phase              appPhase
	prejoinNick        string
	prejoinRoom        string
	prejoinField       prejoinField
	prejoinError       string
	roomCursor         int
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
		phase:              phasePreJoin,
		prejoinNick:        cfg.Nickname,
		prejoinRoom:        cfg.Room,
		prejoinField:       prejoinFieldNick,
		prejoinError:       "",
		roomCursor:         0,
		inputCursor:        0,
		inputOffset:        0,
		inputHistory:       nil,
		historyIndex:       -1,
		historyTemp:        "",
		theme: UITheme{
			Border:       lipgloss.Color("111"),
			Muted:        lipgloss.Color("245"),
			Accent:       lipgloss.Color("51"),
			Success:      lipgloss.Color("42"),
			Warning:      lipgloss.Color("220"),
			Error:        lipgloss.Color("203"),
			System:       lipgloss.Color("117"),
			InputBg:      lipgloss.Color("236"),
			ActiveBorder: lipgloss.Color("87"),
		},
	}
}

func (m *model) Init() tea.Cmd {
	if m.phase == phasePreJoin {
		m.setStatus(statusInfo, "Set your name and room, then press Enter to join.", 0)
		return nil
	}
	return m.connectCmd()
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
		}

		if m.phase == phasePreJoin {
			cmd := m.handlePreJoinKey(msg)
			return m, cmd
		}

		switch msg.String() {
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
		}

		if m.focusedPane == focusInput {
			if m.handleInputKey(msg) {
				return m, nil
			}
		}

		if m.focusedPane == focusRooms {
			switch msg.String() {
			case "tab":
				m.switchAdjacentRoom(1)
				return m, nil
			case "up":
				m.moveRoomCursor(-1)
				return m, nil
			case "down":
				m.moveRoomCursor(1)
				return m, nil
			case "enter":
				m.switchToCursorRoom()
				return m, nil
			}
		}

		if m.focusedPane == focusChat {
			switch msg.String() {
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
			}
		}
	}
	return m, nil
}

func reconnectCmd(m *model) tea.Cmd {
	return func() tea.Msg {
		return reconnectResultMsg{err: m.connect()}
	}
}

func (m *model) connectCmd() tea.Cmd {
	return func() tea.Msg {
		return reconnectResultMsg{err: m.connect()}
	}
}

func (m *model) connect() error {
	_ = m.ws.Close()
	wsURL := fmt.Sprintf("ws://%s:%d/ws?nick=%s&room=%s", m.cfg.ServerHost, m.cfg.ServerPort, m.nick, m.currentRoom)
	if err := m.ws.Connect(wsURL); err != nil {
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

func (m *model) handlePreJoinKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "tab", "shift+tab":
		if m.prejoinField == prejoinFieldNick {
			m.prejoinField = prejoinFieldRoom
		} else {
			m.prejoinField = prejoinFieldNick
		}
		return nil
	case "enter":
		return m.submitPreJoin()
	case "backspace":
		if m.prejoinField == prejoinFieldNick {
			m.prejoinNick = trimLastRune(m.prejoinNick)
		} else {
			m.prejoinRoom = trimLastRune(m.prejoinRoom)
		}
		m.prejoinError = ""
		return nil
	}

	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		if m.prejoinField == prejoinFieldNick {
			m.prejoinNick += msg.String()
		} else {
			m.prejoinRoom += msg.String()
		}
		m.prejoinError = ""
	}
	return nil
}

func (m *model) submitPreJoin() tea.Cmd {
	limits := protocol.DefaultLimits()
	nick := strings.TrimSpace(m.prejoinNick)
	room := strings.TrimSpace(m.prejoinRoom)

	if err := protocol.ValidateNickname(nick, limits); err != nil {
		m.prejoinError = err.Error()
		return nil
	}
	if err := protocol.ValidateRoom(room, limits); err != nil {
		m.prejoinError = err.Error()
		return nil
	}

	m.nick = nick
	m.currentRoom = room
	m.rooms = []string{room}
	m.messages = map[string][]messageLine{room: {}}
	m.roomCursor = 0
	m.prejoinError = ""
	m.phase = phaseChat
	m.connectionState = connectionReconnecting
	m.setStatus(statusInfo, "connecting...", 0)
	return m.connectCmd()
}

func trimLastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	return string(runes[:len(runes)-1])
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
	m.syncRoomCursorToCurrent()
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
	m.syncRoomCursorToCurrent()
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
	m.syncRoomCursorToCurrent()
}

func (m *model) moveRoomCursor(delta int) {
	if len(m.rooms) == 0 {
		m.roomCursor = 0
		return
	}
	m.roomCursor += delta
	if m.roomCursor < 0 {
		m.roomCursor = len(m.rooms) - 1
	}
	if m.roomCursor >= len(m.rooms) {
		m.roomCursor = 0
	}
}

func (m *model) switchToCursorRoom() {
	if len(m.rooms) == 0 {
		return
	}
	if m.roomCursor < 0 || m.roomCursor >= len(m.rooms) {
		m.syncRoomCursorToCurrent()
	}
	if m.roomCursor < 0 || m.roomCursor >= len(m.rooms) {
		return
	}
	m.switchRoom(m.rooms[m.roomCursor])
	m.focusedPane = focusInput
}

func (m *model) syncRoomCursorToCurrent() {
	for i, room := range m.rooms {
		if room == m.currentRoom {
			m.roomCursor = i
			return
		}
	}
	if len(m.rooms) > 0 {
		m.roomCursor = 0
	} else {
		m.roomCursor = 0
	}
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
	width := m.width
	height := m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	if m.phase == phasePreJoin {
		return m.renderPreJoin(width, height)
	}

	header := m.renderHeader(width)
	banner := m.renderConnectionBanner(width)
	panes := m.renderPanes(width, height)
	status := m.renderStatusBar(width)
	hint := m.renderCommandHint(width)
	input := m.renderInput(width)
	footer := m.renderFooterHelp(width)

	sections := []string{header}
	if banner != "" {
		sections = append(sections, banner)
	}
	sections = append(sections, panes, status)
	if hint != "" {
		sections = append(sections, hint)
	}
	sections = append(sections, input, footer)

	base := strings.Join(sections, "\n")
	if m.showHelp {
		return m.renderHelpOverlay(base, width, height)
	}
	return base
}

func (m *model) renderPreJoin(width, height int) string {
	panelWidth := min(width-6, 86)
	if panelWidth < 58 {
		panelWidth = min(width-4, 58)
	}
	fieldWidth := min(36, max(24, panelWidth-24))

	titleStyle := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true)
	subtitleStyle := lipgloss.NewStyle().Foreground(m.theme.System).Align(lipgloss.Center)
	labelStyle := lipgloss.NewStyle().Foreground(m.theme.Muted).Align(lipgloss.Center)
	activeLabelStyle := lipgloss.NewStyle().Foreground(m.theme.Accent).Bold(true).Align(lipgloss.Center)

	baseFieldStyle := lipgloss.NewStyle().
		Width(fieldWidth).
		Padding(0, 1).
		Align(lipgloss.Left).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Border)
	activeFieldStyle := baseFieldStyle.BorderForeground(m.theme.ActiveBorder).Bold(true)

	nickStyle := baseFieldStyle
	roomStyle := baseFieldStyle
	if m.prejoinField == prejoinFieldNick {
		nickStyle = activeFieldStyle
	}
	if m.prejoinField == prejoinFieldRoom {
		roomStyle = activeFieldStyle
	}

	nickLabel := m.prejoinNick
	if strings.TrimSpace(m.prejoinNick) == "" {
		nickLabel = lipgloss.NewStyle().Foreground(m.theme.Muted).Render("your_name")
	}
	roomLabel := m.prejoinRoom
	if strings.TrimSpace(m.prejoinRoom) == "" {
		roomLabel = lipgloss.NewStyle().Foreground(m.theme.Muted).Render("general")
	}

	ascii := titleStyle.Render(strings.Trim(pingPongASCIIArt, "\n"))
	subtitle := subtitleStyle.Render("Realtime terminal chat")

	nickHeading := labelStyle.Render("Nickname")
	if m.prejoinField == prejoinFieldNick {
		nickHeading = activeLabelStyle.Render("Nickname")
	}
	roomHeading := labelStyle.Render("Room")
	if m.prejoinField == prejoinFieldRoom {
		roomHeading = activeLabelStyle.Render("Room")
	}

	nickField := lipgloss.JoinVertical(lipgloss.Center, nickHeading, nickStyle.Render(nickLabel))
	roomField := lipgloss.JoinVertical(lipgloss.Center, roomHeading, roomStyle.Render(roomLabel))

	helpLine := lipgloss.NewStyle().Foreground(m.theme.Muted).Align(lipgloss.Center).Render("Tab switch field  •  Enter join  •  Ctrl+C quit")
	blocks := []string{
		ascii,
		subtitle,
		"",
		nickField,
		"",
		roomField,
		"",
		helpLine,
	}
	if m.prejoinError != "" {
		blocks = append(blocks, "", lipgloss.NewStyle().Foreground(m.theme.Error).Align(lipgloss.Center).Render(m.prejoinError))
	}
	content := lipgloss.JoinVertical(lipgloss.Center, blocks...)

	panel := lipgloss.NewStyle().
		Width(panelWidth).
		Padding(0, 1).
		Align(lipgloss.Center).
		Border(lipgloss.DoubleBorder()).
		BorderForeground(m.theme.Border).
		Render(content)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, panel)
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
	gap := 1
	rightWidth := width - leftWidth - gap
	if rightWidth < 24 {
		rightWidth = 24
		leftWidth = max(20, width-rightWidth-gap)
	}
	total := leftWidth + gap + rightWidth
	if total > width {
		over := total - width
		rightWidth -= over
	}
	if rightWidth < 20 {
		rightWidth = 20
		leftWidth = max(20, width-rightWidth-gap)
	}
	contentHeight := height - 9
	if m.showHelp {
		contentHeight -= 6
	}
	if m.renderCommandHint(width) != "" {
		contentHeight -= 1
	}
	if contentHeight < 6 {
		contentHeight = 6
	}

	// Pane styles apply 1-char border and horizontal padding (total +4 width, +2 height).
	// Reserve that chrome here so the final rendered panes fit the terminal width.
	roomInnerWidth := max(1, leftWidth-4)
	chatInnerWidth := max(1, rightWidth-4)
	paneInnerHeight := max(1, contentHeight-2)

	roomPane := m.renderRooms(roomInnerWidth, paneInnerHeight)
	chatPane := m.renderChat(chatInnerWidth, paneInnerHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, roomPane, strings.Repeat(" ", gap), chatPane)
}

func (m *model) renderRooms(width, height int) string {
	title := lipgloss.NewStyle().Bold(true).Render("Rooms (Enter to switch)")
	b := strings.Builder{}
	b.WriteString(title + "\n")
	for i, room := range m.rooms {
		marker := " "
		if m.focusedPane == focusRooms && i == m.roomCursor {
			marker = ">"
		}
		roomText := room
		if room == m.currentRoom {
			roomText = lipgloss.NewStyle().Bold(true).Foreground(m.theme.Accent).Render(room)
		}
		b.WriteString(fmt.Sprintf("%s %s\n", marker, roomText))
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

func (m *model) renderCommandHint(width int) string {
	if m.focusedPane != focusInput {
		return ""
	}
	trimmed := strings.TrimSpace(m.input)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.Contains(trimmed, " ") {
		return ""
	}
	usage := CommandUsageHint(trimmed)
	if usage == "" && len(m.commandSuggestions) == 0 {
		return ""
	}
	parts := []string{}
	if usage != "" {
		parts = append(parts, "usage: "+usage)
	}
	if len(m.commandSuggestions) > 0 {
		parts = append(parts, "suggest: "+m.renderSuggestionsInline())
	}
	text := strings.Join(parts, " | ")
	return lipgloss.NewStyle().Width(width).Padding(0, 1).Foreground(m.theme.Muted).Render(text)
}

func (m *model) renderInput(width int) string {
	prefix := m.inputPrefix()
	contentWidth := max(10, width-4)
	available := max(1, contentWidth-lipgloss.Width(prefix))
	input := m.renderInputContent(available)
	style := lipgloss.NewStyle().Width(width).Padding(0, 1).Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.Border)
	if m.focusedPane == focusInput {
		style = style.BorderForeground(m.theme.ActiveBorder)
	}
	return style.Render(prefix + input)
}

func (m *model) renderFooterHelp(width int) string {
	help := "Enter send | Tab complete | Ctrl+F focus | Rooms: up/down + Enter | ? help"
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
	b.WriteString("  Rooms pane: Up/Down + Enter to switch rooms\n")
	b.WriteString("  Ctrl+N/Ctrl+P: cycle rooms\n")
	b.WriteString("  Chat pane: Up/Down/PgUp/PgDn/End scroll\n")
	b.WriteString("  Input history navigation is disabled\n")
	b.WriteString("  Ctrl+F: cycle pane focus\n")
	b.WriteString("  Ctrl+R: reconnect\n")
	b.WriteString("  ?: toggle this panel\n")
	style := lipgloss.NewStyle().Width(width).Border(lipgloss.RoundedBorder()).BorderForeground(m.theme.Border).Padding(0, 1)
	return style.Render(b.String())
}

func (m *model) renderHelpOverlay(base string, width, height int) string {
	_ = base
	panelWidth := min(width-6, 60)
	if panelWidth < 30 {
		panelWidth = min(width-4, 40)
	}
	panel := m.renderHelpPanel(panelWidth)
	hint := lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Press ? to close")
	modal := lipgloss.JoinVertical(lipgloss.Center, panel, hint)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, modal)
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

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func overlayCenter(overlay, base string, width, height int) string {
	if width <= 0 || height <= 0 {
		return base
	}
	overlayLines := strings.Split(overlay, "\n")
	baseLines := strings.Split(base, "\n")

	oh := len(overlayLines)
	bh := len(baseLines)
	if bh < height {
		for i := bh; i < height; i++ {
			baseLines = append(baseLines, strings.Repeat(" ", width))
		}
		bh = len(baseLines)
	}

	startY := (height - oh) / 2
	if startY < 0 {
		startY = 0
	}
	if startY+oh > bh {
		oh = bh - startY
	}

	for i := 0; i < oh; i++ {
		oLine := overlayLines[i]
		oWidth := lipgloss.Width(oLine)
		startX := (width - oWidth) / 2
		if startX < 0 {
			startX = 0
		}
		baseLines[startY+i] = replaceSegment(baseLines[startY+i], oLine, startX, width)
	}

	return strings.Join(baseLines, "\n")
}

func replaceSegment(line, overlay string, startX, totalWidth int) string {
	if totalWidth <= 0 {
		return line
	}
	if line == "" {
		line = strings.Repeat(" ", totalWidth)
	}
	lineRunes := []rune(line)
	if len(lineRunes) < totalWidth {
		lineRunes = append(lineRunes, []rune(strings.Repeat(" ", totalWidth-len(lineRunes)))...)
	}
	overlayRunes := []rune(overlay)
	if startX >= len(lineRunes) {
		return line
	}
	maxCopy := len(overlayRunes)
	if startX+maxCopy > len(lineRunes) {
		maxCopy = len(lineRunes) - startX
	}
	copy(lineRunes[startX:startX+maxCopy], overlayRunes[:maxCopy])
	return string(lineRunes)
}

func (m *model) handleInputKey(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "enter":
		line := strings.TrimSpace(m.input)
		if line == "" {
			return true
		}
		m.addHistory(line)
		m.resetInput()
		if strings.HasPrefix(line, "/") {
			cmd := m.handleCommand(line)
			if cmd != nil {
				return true
			}
			return true
		}
		err := m.ws.Send(protocol.Envelope{Type: protocol.TypeChat, Body: line})
		if err != nil {
			m.setStatus(statusError, "send failed: "+err.Error(), 0)
			return true
		}
		m.setStatus(statusSuccess, "message sent", 2*time.Second)
		return true
	case "tab":
		if m.tryAutocomplete() {
			return true
		}
		return true
	case "left":
		m.moveCursor(-1)
		return true
	case "right":
		m.moveCursor(1)
		return true
	case "home":
		m.moveCursorToStart()
		return true
	case "end":
		m.moveCursorToEnd()
		return true
	case "backspace":
		m.deleteCharBeforeCursor()
		return true
	case "ctrl+w":
		m.deleteWordBeforeCursor()
		return true
	case "ctrl+u":
		m.clearInput()
		return true
	case "ctrl+a":
		m.moveCursorToStart()
		return true
	case "ctrl+e":
		m.moveCursorToEnd()
		return true
	case "ctrl+d":
		m.deleteCharAtCursor()
		return true
	}

	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		m.insertRunes([]rune(msg.String()))
		return true
	}
	return false
}

func (m *model) inputPrefix() string {
	return fmt.Sprintf("[%s@%s] > ", m.nick, m.currentRoom)
}

func (m *model) renderInputContent(available int) string {
	m.syncInputOffset(available)
	inputRunes := []rune(m.input)
	start := m.inputOffset
	end := start + available
	if end > len(inputRunes) {
		end = len(inputRunes)
	}
	visible := inputRunes[start:end]
	visibleStr := string(visible)

	if m.input == "" {
		if m.focusedPane == focusInput {
			cursor := m.renderCursor(" ")
			hint := lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Type a message or /help")
			return cursor + hint
		}
		return lipgloss.NewStyle().Foreground(m.theme.Muted).Render("Type message or /help")
	}

	if m.focusedPane != focusInput {
		return visibleStr
	}

	cursorIndex := m.inputCursor - start
	if cursorIndex < 0 {
		cursorIndex = 0
	}
	if cursorIndex > len(visible) {
		cursorIndex = len(visible)
	}

	if cursorIndex == len(visible) {
		return visibleStr + m.renderCursor(" ")
	}

	b := strings.Builder{}
	for i, r := range visible {
		if i == cursorIndex {
			b.WriteString(m.renderCursor(string(r)))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m *model) renderCursor(ch string) string {
	return lipgloss.NewStyle().Reverse(true).Render(ch)
}

func (m *model) resetInput() {
	m.input = ""
	m.inputCursor = 0
	m.inputOffset = 0
	m.resetSuggestions()
	m.historyIndex = -1
	m.historyTemp = ""
}

func (m *model) clearInput() {
	m.input = ""
	m.inputCursor = 0
	m.inputOffset = 0
	m.updateSuggestions()
}

func (m *model) addHistory(line string) {
	if line == "" {
		return
	}
	if len(m.inputHistory) > 0 && m.inputHistory[len(m.inputHistory)-1] == line {
		return
	}
	m.inputHistory = append(m.inputHistory, line)
}

func (m *model) navigateHistory(direction int) {
	if len(m.inputHistory) == 0 {
		return
	}
	if m.historyIndex == -1 {
		m.historyTemp = m.input
		if direction < 0 {
			m.historyIndex = len(m.inputHistory) - 1
		} else {
			return
		}
	} else {
		m.historyIndex += direction
		if m.historyIndex < 0 {
			m.historyIndex = -1
			m.setInput(m.historyTemp)
			return
		}
		if m.historyIndex >= len(m.inputHistory) {
			m.historyIndex = len(m.inputHistory) - 1
			return
		}
	}
	m.setInput(m.inputHistory[m.historyIndex])
}

func (m *model) setInput(value string) {
	m.input = value
	m.inputCursor = len([]rune(value))
	m.inputOffset = 0
	m.updateSuggestions()
}

func (m *model) insertRunes(chars []rune) {
	if len(chars) == 0 {
		return
	}
	runes := []rune(m.input)
	if m.inputCursor < 0 {
		m.inputCursor = 0
	}
	if m.inputCursor > len(runes) {
		m.inputCursor = len(runes)
	}
	left := append([]rune{}, runes[:m.inputCursor]...)
	right := append([]rune{}, runes[m.inputCursor:]...)
	runes = append(left, append(chars, right...)...)
	m.inputCursor += len(chars)
	m.input = string(runes)
	m.updateSuggestions()
}

func (m *model) deleteCharBeforeCursor() {
	runes := []rune(m.input)
	if m.inputCursor <= 0 || len(runes) == 0 {
		return
	}
	runes = append(runes[:m.inputCursor-1], runes[m.inputCursor:]...)
	m.inputCursor--
	m.input = string(runes)
	m.updateSuggestions()
}

func (m *model) deleteCharAtCursor() {
	runes := []rune(m.input)
	if m.inputCursor < 0 || m.inputCursor >= len(runes) {
		return
	}
	runes = append(runes[:m.inputCursor], runes[m.inputCursor+1:]...)
	m.input = string(runes)
	m.updateSuggestions()
}

func (m *model) deleteWordBeforeCursor() {
	runes := []rune(m.input)
	if m.inputCursor <= 0 || len(runes) == 0 {
		return
	}
	idx := m.inputCursor
	for idx > 0 && runes[idx-1] == ' ' {
		idx--
	}
	for idx > 0 && runes[idx-1] != ' ' {
		idx--
	}
	runes = append(runes[:idx], runes[m.inputCursor:]...)
	m.inputCursor = idx
	m.input = string(runes)
	m.updateSuggestions()
}

func (m *model) moveCursor(delta int) {
	runes := []rune(m.input)
	m.inputCursor += delta
	if m.inputCursor < 0 {
		m.inputCursor = 0
	}
	if m.inputCursor > len(runes) {
		m.inputCursor = len(runes)
	}
}

func (m *model) moveCursorToStart() {
	m.inputCursor = 0
}

func (m *model) moveCursorToEnd() {
	m.inputCursor = len([]rune(m.input))
}

func (m *model) moveWordLeft() {
	runes := []rune(m.input)
	idx := m.inputCursor
	for idx > 0 && runes[idx-1] == ' ' {
		idx--
	}
	for idx > 0 && runes[idx-1] != ' ' {
		idx--
	}
	m.inputCursor = idx
}

func (m *model) moveWordRight() {
	runes := []rune(m.input)
	idx := m.inputCursor
	for idx < len(runes) && runes[idx] != ' ' {
		idx++
	}
	for idx < len(runes) && runes[idx] == ' ' {
		idx++
	}
	m.inputCursor = idx
}

func (m *model) syncInputOffset(available int) {
	if available <= 0 {
		m.inputOffset = 0
		return
	}
	if m.inputCursor < m.inputOffset {
		m.inputOffset = m.inputCursor
		return
	}
	if m.inputCursor >= m.inputOffset+available {
		m.inputOffset = m.inputCursor - available + 1
	}
}

func (m *model) renderSuggestionsInline() string {
	items := make([]string, 0, len(m.commandSuggestions))
	for i, suggestion := range m.commandSuggestions {
		if i == m.suggestionIndex {
			items = append(items, "["+suggestion+"]")
			continue
		}
		items = append(items, suggestion)
	}
	return strings.Join(items, " ")
}
