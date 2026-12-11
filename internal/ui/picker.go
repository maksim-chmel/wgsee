package ui

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ErrCancelled is returned by Pick when the user quits without choosing.
var ErrCancelled = errors.New("cancelled")

// Choice is one line of the picker.
type Choice struct{ Title, Detail string }

// Pick shows a list and returns the index the user chose with Enter. Nothing
// is ever chosen for the user, not even when there is a single entry.
func Pick(title string, choices []Choice) (int, error) {
	if len(choices) == 0 {
		return 0, errors.New("nothing to choose from")
	}
	final, err := tea.NewProgram(picker{title: title, choices: choices, chosen: -1}, tea.WithAltScreen()).Run()
	if err != nil {
		return 0, err
	}
	p := final.(picker)
	if p.chosen < 0 {
		return 0, ErrCancelled
	}
	return p.chosen, nil
}

type picker struct {
	title          string
	choices        []Choice
	cursor, chosen int
	top            int // first visible row
	width, height  int
}

func (p picker) Init() tea.Cmd { return nil }

func (p picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			p.cursor = max(p.cursor-1, 0)
		case "down", "j":
			p.cursor = min(p.cursor+1, len(p.choices)-1)
		case "home", "g":
			p.cursor = 0
		case "end", "G":
			p.cursor = len(p.choices) - 1
		case "enter":
			p.chosen = p.cursor
			return p, tea.Quit
		case "q", "esc", "ctrl+c":
			return p, tea.Quit
		}
	}
	p.top = scrollTop(p.top, p.cursor, p.rows())
	return p, nil
}

// rows is how many entries fit: the box takes borders, title, blank lines and hint.
func (p picker) rows() int { return max(min(len(p.choices), p.height-8), 1) }

// scrollTop keeps the cursor inside the visible window.
func scrollTop(top, cursor, rows int) int {
	if cursor < top {
		return cursor
	}
	if cursor >= top+rows {
		return cursor - rows + 1
	}
	return top
}

func (p picker) View() string {
	if p.width == 0 {
		return ""
	}
	if p.width < 30 || p.height < 10 {
		return lipgloss.NewStyle().Width(max(p.width, 1)).Render("Make the window larger. q quits.")
	}
	inner := min(p.width-8, 60) // text width; the box adds padding and borders
	rows := p.rows()
	var lines []string
	lines = append(lines, styleTitle.Render(truncate(printable(p.title), inner)), "")
	for i := p.top; i < min(p.top+rows, len(p.choices)); i++ {
		c := p.choices[i]
		name := truncate(printable(c.Title), max(inner-2-len(printable(c.Detail))-2, 8))
		gap := max(inner-2-lipgloss.Width(name)-lipgloss.Width(printable(c.Detail)), 1)
		row := name + strings.Repeat(" ", gap) + styleDim.Render(printable(c.Detail))
		if i == p.cursor {
			row = lipgloss.NewStyle().Background(colSelBg).Bold(true).Render(
				styleAccent.Render("› ") + name + strings.Repeat(" ", gap) + printable(c.Detail))
			lines = append(lines, row)
			continue
		}
		lines = append(lines, "  "+row)
	}
	if len(p.choices) > rows {
		lines = append(lines, styleDim.Render(fmt.Sprintf("  %d–%d of %d", p.top+1, p.top+rows, len(p.choices))))
	}
	lines = append(lines, "", styleDim.Render("↑/↓ move · enter choose · q quit"))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colBorder).
		Padding(0, 2).Width(inner + 4).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(p.width, p.height, lipgloss.Center, lipgloss.Center, box)
}
