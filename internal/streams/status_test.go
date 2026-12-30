package streams

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/micro-nova/amplipi-go/internal/models"
)

type infoLog struct {
	mu    sync.Mutex
	infos []models.StreamInfo
}

func (l *infoLog) add(i models.StreamInfo) { l.mu.Lock(); l.infos = append(l.infos, i); l.mu.Unlock() }
func (l *infoLog) last() models.StreamInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.infos) == 0 {
		return models.StreamInfo{}
	}
	return l.infos[len(l.infos)-1]
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A player that cannot start is reported as an error with its own explanation,
// keeps being retried, and is reported healthy again once it stays up.
func TestSubprocStream_ReportsFailureAndRecovery(t *testing.T) {
	flag := t.TempDir() + "/network-up"
	var log infoLog
	var ss SubprocStream
	ss.setStatusFunc(log.add)
	ss.setInfo(models.StreamInfo{Name: "Spotify", State: "stopped"})
	ss.sup = NewSupervisor("test", func() *exec.Cmd {
		return exec.Command("sh", "-c", `[ -e "$0" ] && exec sleep 30; echo "fatal: no network" >&2; echo bye >&2; exit 1`, flag)
	})
	ss.sup.retryForever = true
	ss.sup.maxFails = 3
	ss.sup.fastFailSec = 0.2
	ss.sup.initialBackoff = 5 * time.Millisecond
	ss.sup.maxBackoff = 20 * time.Millisecond

	if err := ss.activateBase(context.Background(), 0, ""); err != nil {
		t.Fatal(err)
	}
	defer ss.deactivateBase(context.Background())

	waitUntil(t, "error state", func() bool { return log.last().State == StateError })
	if got := log.last(); got.Name != "Spotify" || !strings.Contains(got.Error, "fatal: no network") {
		t.Errorf("error report = %+v, want the child's own explanation", got)
	}
	if err := exec.Command("touch", flag).Run(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "recovery", func() bool { i := log.last(); return i.State == "stopped" && i.Error == "" })

	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.infos) != 3 { // started, failing, recovered
		t.Errorf("got %d reports, want 3: %+v", len(log.infos), log.infos)
	}
}

func TestSubprocStream_ReportsMissingProgram(t *testing.T) {
	var log infoLog
	var ss SubprocStream
	ss.setStatusFunc(log.add)
	ss.sup = NewSupervisor("test", func() *exec.Cmd { return exec.Command("/nonexistent/player") })
	if err := ss.activateBase(context.Background(), 0, ""); err != nil {
		t.Fatal(err)
	}
	defer ss.deactivateBase(context.Background())
	waitUntil(t, "error state", func() bool { return log.last().State == StateError })
	if got := log.last().Error; got != "player is not installed" {
		t.Errorf("Error = %q", got)
	}
}

func TestPandora_WithoutLoginIsNotStarted(t *testing.T) {
	var log infoLog
	s := NewPandoraStream("Pandora", "", "", "", nil)
	s.setStatusFunc(log.add)
	if err := s.Activate(context.Background(), 0, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if s.sup != nil {
		t.Error("pianobar must not be started without a login")
	}
	if got := log.last(); got.State != StateError || got.Error == "" {
		t.Errorf("info = %+v, want an error that explains it", got)
	}
	if err := s.Deactivate(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestPhysicalOutputDevice_ExternalCard(t *testing.T) {
	t.Setenv(USBDACCardEnv, "")
	defer externalUSBDAC.Store(false)
	for _, tt := range []struct {
		external bool
		want     string
	}{{false, "ch0 ch1 ch2 ch3"}, {true, "ch0 xch1 xch2 xch3"}} {
		if err := SetUSBDAC("Card", tt.external); err != nil {
			t.Fatal(err)
		}
		var got []string
		for src := 0; src < 4; src++ {
			got = append(got, PhysicalOutputDevice(src))
		}
		if s := strings.Join(got, " "); s != tt.want {
			t.Errorf("external=%v: %s, want %s", tt.external, s, tt.want)
		}
	}
}
