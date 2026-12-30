package hardware

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// USBDAC is a multichannel USB sound card that provides the DACs for sources
// 1-3 (the second to fourth source).
type USBDAC struct {
	CardID   string // ALSA card id, e.g. "ICUSBAUDIO7D"
	Name     string // product name as reported by the card
	USBID    string // "vendor:product"
	Channels int    // most playback channels in any of its formats

	// Onboard is true for the CM6206 soldered to the AmpliPi controller board.
	// Its outputs are wired to the preamp's internal inputs. Any other card is
	// external and is cabled to the RCA jacks of sources 1-3.
	Onboard bool
}

// minUSBDACChannels: three stereo sources, one pair each, from a 7.1 card. The
// ALSA config (scripts/lib/30-alsa.sh) opens the card with 8 channels.
const minUSBDACChannels = 8

// onboardCardID is the name the stock AmpliPi udev rule gives the onboard card.
const onboardCardID = "cmedia8chint"

var (
	// " 1 [ICUSBAUDIO7D   ]: USB-Audio - ICUSBAUDIO7D"
	cardLine     = regexp.MustCompile(`(?m)^\s*(\d+)\s+\[(\S+)\s*\]:\s*\S+\s+-\s+(.*)$`)
	channelsLine = regexp.MustCompile(`(?m)^\s*Channels:\s*(\d+)\s*$`)
	// The CM6206 sits on port 3 of the controller board's hub.
	onboardPort = regexp.MustCompile(`/\d+-1\.3/`)
)

// DetectUSBDAC finds the USB sound card that feeds sources 1-3, or nil.
func DetectUSBDAC() *USBDAC {
	return detectUSBDAC("/proc/asound", "/sys/class/sound")
}

// detectUSBDAC picks the onboard card if it works, else the external card with
// the most playback channels. Cards with fewer than 8 channels are ignored.
func detectUSBDAC(procRoot, sysRoot string) *USBDAC {
	data, err := os.ReadFile(filepath.Join(procRoot, "cards"))
	if err != nil {
		return nil
	}
	var best *USBDAC
	for _, m := range cardLine.FindAllStringSubmatch(string(data), -1) {
		num, id, name := m[1], m[2], strings.TrimSpace(m[3])
		usbID, err := os.ReadFile(filepath.Join(procRoot, "card"+num, "usbid"))
		if err != nil {
			continue // not a USB card
		}
		d := &USBDAC{
			CardID:   id,
			Name:     name,
			USBID:    strings.TrimSpace(string(usbID)),
			Channels: playbackChannels(filepath.Join(procRoot, "card"+num)),
		}
		if d.Channels < minUSBDACChannels {
			continue
		}
		path, _ := filepath.EvalSymlinks(filepath.Join(sysRoot, "card"+num, "device"))
		d.Onboard = id == onboardCardID ||
			(strings.HasPrefix(d.USBID, "0d8c:") && onboardPort.MatchString(path))
		if d.Onboard {
			return d
		}
		if best == nil || d.Channels > best.Channels {
			best = d
		}
	}
	return best
}

// playbackChannels returns the highest channel count in the Playback sections
// of a USB card's stream descriptions (/proc/asound/cardN/stream*).
func playbackChannels(cardDir string) int {
	files, _ := filepath.Glob(filepath.Join(cardDir, "stream*"))
	most := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		_, playback, ok := strings.Cut(string(data), "\nPlayback:")
		if !ok {
			continue
		}
		playback, _, _ = strings.Cut(playback, "\nCapture:")
		for _, m := range channelsLine.FindAllStringSubmatch(playback, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil && n > most {
				most = n
			}
		}
	}
	return most
}
