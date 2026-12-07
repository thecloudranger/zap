package cli

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// progress draws one live status line on stderr while zap scans, on a terminal only:
// a spinner while it finds repositories, then a bar that fills as it inspects them.
type progress struct {
	mu      sync.Mutex
	cmd     *cobra.Command
	on      bool
	color   bool
	start   time.Time
	folders int
	repos   int
	total   int
	frame   int
	stop    chan struct{}
	stopped sync.WaitGroup
	drawn   bool
}

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func newProgress(cmd *cobra.Command, _ Deps, quiet bool) *progress {
	p := &progress{cmd: cmd, on: !quiet && term.IsTerminal(int(os.Stderr.Fd())),
		color: os.Getenv("NO_COLOR") == "", start: time.Now()}
	if p.on {
		p.stop = make(chan struct{})
		p.stopped.Add(1)
		go p.animate()
	}
	return p
}

func (p *progress) animate() {
	defer p.stopped.Done()
	t := time.NewTicker(80 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			p.mu.Lock()
			p.frame++
			p.draw()
			p.mu.Unlock()
		}
	}
}

// seen records how many folders the search has looked at.
func (p *progress) seen(n int) {
	p.mu.Lock()
	p.folders = n
	p.mu.Unlock()
}

func (p *progress) repo(total int) {
	p.mu.Lock()
	p.repos++
	p.total = total
	p.mu.Unlock()
}

func (p *progress) style(hex, s string) string {
	if !p.color {
		return s
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(s)
}

// draw writes the status line; callers hold p.mu.
func (p *progress) draw() {
	cols := 80
	if c, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && c > 20 {
		cols = c
	}
	spin := p.style(colDone, spinner[p.frame%len(spinner)])
	elapsed := p.style(colFaint, time.Since(p.start).Round(100*time.Millisecond).String())
	var line string
	if p.total == 0 {
		line = fmt.Sprintf("%s Finding repositories  %s  %s", spin,
			p.style(colFaint, thousands(p.folders)+" folders"), elapsed)
	} else {
		label := fmt.Sprintf("%d/%d repositories", p.repos, p.total)
		width := max(10, min(40, cols-len(label)-30))
		line = fmt.Sprintf("%s Inspecting  %s  %s  %s", spin, p.bar(width), label, elapsed)
	}
	_, _ = fmt.Fprintf(p.cmd.ErrOrStderr(), "\r\033[K%s", line)
	p.drawn = true
}

// bar is a thin line that fills from the left, with a half cell at its edge.
func (p *progress) bar(width int) string {
	exact := float64(p.repos) / float64(p.total) * float64(width)
	full := min(width, int(exact))
	half := ""
	rest := width - full
	if full < width && exact-float64(full) >= 0.5 {
		half, rest = "╸", rest-1
	}
	return p.style(colDone, strings.Repeat("━", full)+half) + p.style("#45475A", strings.Repeat("━", rest))
}

func (p *progress) done() {
	if !p.on {
		return
	}
	p.mu.Lock()
	if p.stop != nil {
		close(p.stop)
		p.stop = nil
	}
	p.mu.Unlock()
	p.stopped.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.drawn {
		_, _ = fmt.Fprint(p.cmd.ErrOrStderr(), "\r\033[K")
		p.drawn = false
	}
}

// thousands writes n with commas: 12,200.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
