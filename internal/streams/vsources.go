package streams

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
)

// MaxVSRC is the number of ALSA loopback virtual source slots.
const MaxVSRC = 12

// ErrNoVSRC is returned when no virtual source slots are available.
var ErrNoVSRC = errors.New("no virtual source slots available")

// VSRCAllocator manages a pool of ALSA loopback virtual source indices.
type VSRCAllocator struct {
	mu   sync.Mutex
	used [MaxVSRC]bool
}

// NewVSRCAllocator creates a new VSRCAllocator with all slots free.
func NewVSRCAllocator() *VSRCAllocator {
	return &VSRCAllocator{}
}

// Alloc returns the next free vsrc index, or ErrNoVSRC if all are taken.
func (v *VSRCAllocator) Alloc() (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	for i := 0; i < MaxVSRC; i++ {
		if !v.used[i] {
			v.used[i] = true
			return i, nil
		}
	}
	return -1, ErrNoVSRC
}

// Free releases a vsrc index back to the pool.
func (v *VSRCAllocator) Free(vsrc int) {
	if vsrc < 0 || vsrc >= MaxVSRC {
		return
	}
	v.mu.Lock()
	v.used[vsrc] = false
	v.mu.Unlock()
}

// VirtualCaptureDevice returns the ALSA PCM name for reading from this vsrc.
// Format: "lb{vsrc}p" — the playback side of the loopback (what the stream outputs).
func VirtualCaptureDevice(vsrc int) string {
	return fmt.Sprintf("lb%dp", vsrc)
}

// VirtualOutputDevice returns the ALSA PCM name for writing to this vsrc.
// Format: "lb{vsrc}c" — the capture side of the loopback (where stream audio enters).
func VirtualOutputDevice(vsrc int) string {
	return fmt.Sprintf("lb%dc", vsrc)
}

// loopbackCardIDs are the snd-aloop card IDs created by scripts/lib/30-alsa.sh
// (the kernel strips the underscore from "Loopback_1", hence "Loopback1").
var loopbackCardIDs = [...]string{"Loopback", "Loopback1", "Loopback2", "Loopback3", "Loopback4", "Loopback5"}

// VirtualOutputPCM returns the hardware PCM that VirtualOutputDevice(vsrc)
// plays into, per the shipped asound.conf: lb0c-lb5c are dmix on device 0 of
// cards Loopback..Loopback5, lb6c-lb11c on device 1 of the same cards. The
// playback side of that card/device is opened only by the stream on vsrc, so
// /proc/asound/<card>/pcm<device>p shows whether that stream has its audio
// output open.
func VirtualOutputPCM(vsrc int) (card string, device int) {
	n := len(loopbackCardIDs)
	return loopbackCardIDs[vsrc%n], vsrc / n
}

// USBDACCardEnv names the environment variable that /etc/asound.conf reads to
// find the USB sound card. Child processes inherit it from the daemon.
const USBDACCardEnv = "AMPLIPI_USB_DAC"

// externalUSBDAC selects the PCMs for an external card (see SetUSBDAC).
var externalUSBDAC atomic.Bool

// SetUSBDAC tells the players which ALSA card feeds sources 1-3 and whether it
// is an external one cabled to the RCA jacks. Call before starting streams.
func SetUSBDAC(cardID string, external bool) error {
	externalUSBDAC.Store(external)
	return os.Setenv(USBDACCardEnv, cardID)
}

// PhysicalOutputDevice returns the ALSA PCM name for a physical source.
// ch0 = HiFiBerry; ch1-ch3 = the onboard USB DAC; xch1-xch3 = an external USB
// card, which has its own channel order and level.
func PhysicalOutputDevice(physSrc int) string {
	if physSrc >= 1 && externalUSBDAC.Load() {
		return fmt.Sprintf("xch%d", physSrc)
	}
	return fmt.Sprintf("ch%d", physSrc)
}
