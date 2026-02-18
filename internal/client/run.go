package client

import tea "github.com/charmbracelet/bubbletea"

func Run(cfg Config) error {
	ws := &SocketClient{}
	m := NewModel(cfg, ws)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}
