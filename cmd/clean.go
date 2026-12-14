package cmd

import (
	"fmt"
	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/sebastianappelberg/disk/pkg/caches"
	"github.com/sebastianappelberg/disk/pkg/clean"
	"github.com/sebastianappelberg/disk/pkg/storage"
	"github.com/sebastianappelberg/mathx"
	"github.com/spf13/cobra"
	"io"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	baseStyle = lipgloss.NewStyle().
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240"))
)

const minTableWidth = 67

type KeyMap struct {
	Up      key.Binding
	Down    key.Binding
	Delete  key.Binding
	Exclude key.Binding
	Exit    key.Binding
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.Delete, k.Exclude, k.Exit}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Up, k.Down, k.Delete}}
}

// model is the clean TUI. totalReclaimed is the size moved to the Trash this
// run; total is the reclaimable size: what is still listed plus what has been
// reclaimed.
type model struct {
	table          table.Model
	help           help.Model
	keyMap         KeyMap
	windowWidth    int
	dialogWidth    int
	dialogHeight   int
	tableWidth     int
	totalReclaimed int64
	total          int64
	cleanableFiles []clean.CleanableFile
	inProgressWg   *sync.WaitGroup
	unshown        *unshownErrors
	// errMsg is shown in the bottom bar in place of the help when set.
	errMsg string
}

func (m model) Init() tea.Cmd {
	//return m.spinner.Tick
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd, removeCmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		height := msg.Height - 5
		m.windowWidth = msg.Width
		m.table.SetHeight(height)
		m.dialogWidth = msg.Width - m.tableWidth - 14
		m.dialogHeight = height + 3
	case tea.KeyMsg:
		// An error from a failed removal is shown until the next key press.
		m.errMsg = ""
		switch msg.String() {
		case "esc":
			if m.table.Focused() {
				m.table.Blur()
			} else {
				m.table.Focus()
			}
		case "q", "ctrl+c":
			return m, tea.Quit
		case "e", "enter":
			cursor := m.table.Cursor()
			if len(m.table.Rows()) > 0 && cursor < len(m.table.Rows()) {
				file := m.cleanableFiles[cursor]
				m.total -= file.Size
				m.asyncAction(func() {
					file.Exclude()
				})
				m.cleanableFiles = slices.Delete(m.cleanableFiles, cursor, cursor+1)
				m.table.SetRows(slices.Delete(m.table.Rows(), cursor, cursor+1))
			}
		case "w", "backspace":
			cursor := m.table.Cursor()
			if len(m.table.Rows()) > 0 && cursor < len(m.table.Rows()) {
				file := m.cleanableFiles[cursor]
				row := m.table.Rows()[cursor]
				m.totalReclaimed += file.Size
				removeCmd = m.removeCmd(file, row, cursor)
				m.cleanableFiles = slices.Delete(m.cleanableFiles, cursor, cursor+1)
				m.table.SetRows(slices.Delete(m.table.Rows(), cursor, cursor+1))
			}
		}
	case *removeResultMsg:
		m.unshown.remove(msg)
		if msg.err != nil {
			// Undo what the remove key did, so the item can be retried or excluded.
			m.totalReclaimed -= msg.file.Size
			i := min(msg.index, len(m.cleanableFiles))
			cursor := m.table.Cursor()
			if cursor >= i {
				// Keep the selected row selected when the restored row is
				// inserted above it.
				cursor++
			}
			m.cleanableFiles = slices.Insert(m.cleanableFiles, i, msg.file)
			m.table.SetRows(slices.Insert(m.table.Rows(), i, msg.row))
			// SetCursor also clamps a cursor of -1, which moving around an
			// empty table leaves behind, back onto a row.
			m.table.SetCursor(cursor)
			m.errMsg = msg.Error()
		}
		return m, nil
	}
	m.table, cmd = m.table.Update(msg)
	if removeCmd != nil {
		// Return the removal on its own rather than in a tea.Batch: a batch
		// is unpacked by a later message, which never comes if the user quits
		// first, and then inProgressWg.Wait() after Run() would block forever.
		// The table returns no command for the remove keys.
		return m, removeCmd
	}
	return m, cmd
}

// removeResultMsg reports the outcome of moving a file to the Trash.
type removeResultMsg struct {
	file  clean.CleanableFile
	row   table.Row
	index int
	err   error
}

func (r *removeResultMsg) Error() string {
	return fmt.Sprintf("Could not move %s to the Trash: %v", r.file.Path, r.err)
}

// removeCmd returns a command that moves file to the Trash and reports the
// result. It counts as in progress on inProgressWg from the moment it is
// created, because Bubble Tea doesn't wait for pending commands on quit.
// A failure is also kept in m.unshown until Update has shown it.
func (m model) removeCmd(file clean.CleanableFile, row table.Row, index int) tea.Cmd {
	m.inProgressWg.Add(1)
	return func() tea.Msg {
		defer m.inProgressWg.Done()
		msg := &removeResultMsg{file: file, row: row, index: index, err: file.Remove()}
		if msg.err != nil {
			m.unshown.add(msg)
		}
		return msg
	}
}

// unshownErrors holds failed removals the TUI hasn't shown yet. Bubble Tea
// drops messages that arrive after the user quits, so what is left here once
// all removals have finished gets printed after the TUI exits.
type unshownErrors struct {
	mu   sync.Mutex
	msgs []*removeResultMsg
}

func (u *unshownErrors) add(msg *removeResultMsg) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.msgs = append(u.msgs, msg)
}

func (u *unshownErrors) remove(msg *removeResultMsg) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.msgs = slices.DeleteFunc(u.msgs, func(m *removeResultMsg) bool { return m == msg })
}

// report writes one line per unshown error to w.
func (u *unshownErrors) report(w io.Writer) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, msg := range u.msgs {
		fmt.Fprintln(w, msg.Error())
	}
}

func (m model) asyncAction(action func()) {
	m.inProgressWg.Add(1)
	go func() {
		defer m.inProgressWg.Done()
		action()
	}()
}

func (m model) View() string {
	if m.windowWidth <= 185 {
		// If the window is too narrow then skip rendering the help dialog.
		return lipgloss.JoinVertical(lipgloss.Top,
			m.tableView(),
			m.bottomView(),
		)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.JoinVertical(lipgloss.Top,
			m.tableView(),
			m.bottomView(),
		),
		m.dialogView(),
	)
}

func (m model) tableView() string {
	return baseStyle.Render(m.table.View())
}

func (m model) bottomView() string {
	return baseStyle.Render(
		lipgloss.JoinHorizontal(lipgloss.Right,
			m.statusView(),
			m.reclaimedSpaceView(),
		))
}

var errorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))

// statusView shows the error from a failed removal if there is one, otherwise
// the key help. The error is cut to the width the help normally takes, so the
// bottom bar keeps its layout.
func (m model) statusView() string {
	if m.errMsg != "" {
		return errorStyle.MaxWidth(minTableWidth).MaxHeight(1).Render(" " + m.errMsg)
	}
	return " " + m.help.ShortHelpView(m.keyMap.ShortHelp())
}

func (m model) dialogView() string {
	in := `# disk clean

This is a list of pesky space hoggers that **disk clean** _thinks_ can be removed safely.
Don't worry if you accidentally delete something, deleting from this list means moving it to the recycling bin.
Speaking of which, to complete the cleaning you'll have to empty your bin.

Examples of files and folders it will suggest:
- Clutter in the form caches, dependency folders, build folders, etc. above a given size and age.
- Steam games you haven't played in a while.
- Movies and TV shows that are easy to get a hold of even if you delete them.
- On macOS: caches, logs and Xcode data nothing has touched in a while (30 days by default), whatever path you run it on.

If you exclude a file it will be excluded for all future runs of the **disk clean** command.
To reset your excluded files, delete the "$HOME/.disk/user_config_cache" file. 
`
	r, err := glamour.NewTermRenderer(
		// detect background color and pick either the default dark or light theme
		glamour.WithAutoStyle(),
		glamour.WithWordWrap(m.dialogWidth),
	)
	if err != nil {
		log.Fatal(err)
	}
	out, err := r.Render(in)
	if err != nil {
		log.Fatal(err)
	}
	return baseStyle.
		Height(m.dialogHeight).Render(out)
}

var rightStyle = lipgloss.NewStyle().Align(lipgloss.Right).PaddingRight(1)

func (m model) reclaimedSpaceView() string {
	return rightStyle.
		Width(m.tableWidth - 67).
		Render(fmt.Sprintf("Reclaimed space: %s/%s", storage.FormatSize(m.totalReclaimed), storage.FormatSize(m.total)))
}

func NewCmdClean() *cobra.Command {
	var minSize int
	var minAge int
	var maxPlaytime int
	var cacheMinAge int

	var cmd = &cobra.Command{
		Use:   "clean <path>",
		Args:  cobra.ExactArgs(1),
		Short: "Show a recommendation of folders and files to delete to save space.",
		Long: `Shows a TUI with a table of files and folders that have been marked as candidates for deletion.

Examples of files and folders it will suggest:
- Clutter in the form caches, dependency folders, build folders, etc. above a given size and age.
- Steam games you haven't played in a while.
- Movies and TV shows that are easy to get a hold of even if you delete them.
- On macOS: caches, logs and Xcode data nothing has touched in a while (30 days by default), wherever <path> points.
`,
		Run: func(cmd *cobra.Command, args []string) {
			// To be nice on the user's CPU this command will only use 1/2 of the available CPUs.
			runtime.GOMAXPROCS(mathx.DivCeil(runtime.NumCPU(), 2))

			root := args[0]

			var rows []table.Row
			longestPath := 0
			total := int64(0)

			cleanableFiles := clean.Clean(clean.Args{
				Root:        root,
				MinAge:      minAge,
				MinSize:     minSize,
				MaxPlaytime: maxPlaytime,
				CacheMinAge: &cacheMinAge,
			})

			for _, file := range cleanableFiles {
				path := strings.TrimPrefix(file.Path, root)
				if len(path) > longestPath {
					longestPath = len(path)
				}
				rows = append(rows, table.Row{
					path,
					storage.FormatSize(file.Size),
					file.ModTime.Format(time.DateTime),
				})
				total += file.Size
			}

			sizeColWidth := 8
			lastUsedColWidth := 20
			if longestPath < minTableWidth {
				longestPath = minTableWidth
			}
			columns := []table.Column{
				{Title: "Folder", Width: longestPath},
				{Title: "Size", Width: sizeColWidth},
				{Title: "Last Used", Width: lastUsedColWidth},
			}

			keyMap := KeyMap{
				Up: key.NewBinding(
					key.WithKeys("up", "k"),
					key.WithHelp("↑/k", "up"),
				),
				Down: key.NewBinding(
					key.WithKeys("down", "j"),
					key.WithHelp("↓/j", "down"),
				),
				Delete: key.NewBinding(
					key.WithKeys("w", "backspace"),
					key.WithHelp("w/backspace", "delete"),
				),
				Exclude: key.NewBinding(
					key.WithKeys("e", "enter"),
					key.WithHelp("e/enter", "exclude"),
				),
				Exit: key.NewBinding(
					key.WithKeys("q", "ctrl+c"),
					key.WithHelp("q/ctrl+c", "quit"),
				),
			}

			t := table.New(table.WithColumns(columns), table.WithRows(rows), table.WithFocused(true))
			s := table.DefaultStyles()
			s.Header = s.Header.
				BorderForeground(lipgloss.Color("240")).
				Bold(true)
			s.Selected = s.Selected.
				Foreground(lipgloss.Color("229")).
				Background(lipgloss.Color("57")).
				Bold(false)
			t.SetStyles(s)

			tableWidth := longestPath + sizeColWidth + lastUsedColWidth

			m := model{
				table:          t,
				help:           help.New(),
				keyMap:         keyMap,
				tableWidth:     tableWidth,
				total:          total,
				cleanableFiles: cleanableFiles,
				inProgressWg:   &sync.WaitGroup{},
				unshown:        &unshownErrors{},
			}

			_, err := tea.NewProgram(m, tea.WithMouseCellMotion(), tea.WithAltScreen()).Run()
			if err != nil {
				log.Fatal(err)
			}

			// TODO: Run spinner.
			m.inProgressWg.Wait()
			m.unshown.report(os.Stderr)
			// TODO: Print deletion report. x files deleted, x GB reclaimed.
		},
	}

	cmd.Flags().IntVarP(&minSize, "min-size", "s", 50, "Minimum size of files to include in analysis results specified in megabytes.")
	cmd.Flags().IntVarP(&minAge, "min-age", "a", 90, "Minimum age of files to include in analysis results specified in days.")
	cmd.Flags().IntVarP(&cacheMinAge, "cache-min-age", "c", caches.DefaultMinAge, "Minimum age of macOS cache entries to include in analysis results specified in days.")
	cmd.Flags().IntVarP(&maxPlaytime, "max-playtime", "p", 20, "Maximum playtime of games to include in analysis results specified in hours.")

	return cmd
}
