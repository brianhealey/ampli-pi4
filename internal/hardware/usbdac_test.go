package hardware

import (
	"os"
	"path/filepath"
	"testing"
)

const cardsNoUSB = ` 0 [sndrpihifiberry]: RPi-simple - snd_rpi_hifiberry_dac
                      snd_rpi_hifiberry_dac
 2 [Loopback       ]: Loopback - Loopback
                      Loopback 1
`

const stream71 = `Vendor 7.1 Card at usb-fe980000.usb-1.2, high speed : USB Audio

Playback:
  Status: Stop
  Interface 1
    Altset 1
    Format: S16_LE
    Channels: 8
    Endpoint: 0x01 (1 OUT) (ADAPTIVE)
    Rates: 48000
    Channel map: FL FR FC LFE RL RR SL SR
  Interface 1
    Altset 2
    Format: S16_LE
    Channels: 2
    Rates: 48000

Capture:
  Status: Stop
  Interface 2
    Altset 1
    Channels: 2
`

const streamStereo = `Dongle at usb-1.2, full speed : USB Audio

Playback:
  Status: Stop
  Interface 1
    Altset 1
    Channels: 2

Capture:
  Status: Stop
  Interface 2
    Altset 1
    Channels: 8
`

type fakeCard struct{ num, id, usbID, stream, port string }

func fakeSound(t *testing.T, cards ...fakeCard) (proc, sys string) {
	t.Helper()
	root := t.TempDir()
	proc, sys = filepath.Join(root, "proc"), filepath.Join(root, "sys")
	write := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list := cardsNoUSB
	for _, c := range cards {
		list += " " + c.num + " [" + c.id + "   ]: USB-Audio - Vendor 7.1 Card\n                      Vendor at usb\n"
		write(filepath.Join(proc, "card"+c.num, "usbid"), c.usbID+"\n")
		write(filepath.Join(proc, "card"+c.num, "stream0"), c.stream)
		dev := filepath.Join(root, "devices/usb1/1-1", c.port, c.port+":1.0")
		if err := os.MkdirAll(dev, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(sys, "card"+c.num), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dev, filepath.Join(sys, "card"+c.num, "device")); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(proc, "cards"), list)
	return proc, sys
}

func TestDetectUSBDAC(t *testing.T) {
	external := fakeCard{"1", "Card", "1234:5678", stream71, "1-1.2"}
	// A C-Media card in an external port is not the onboard chip.
	externalCM := fakeCard{"1", "ICUSBAUDIO7D", "0d8c:0102", stream71, "1-1.4"}
	onboard := fakeCard{"8", "ICUSBAUDIO7D_1", "0d8c:0102", stream71, "1-1.3"}
	stereo := fakeCard{"1", "Dongle", "1234:0001", streamStereo, "1-1.2"}

	tests := []struct {
		name    string
		cards   []fakeCard
		want    string // card id, "" for none
		onboard bool
	}{
		{"no USB card", nil, "", false},
		{"stereo card ignored, capture channels not counted", []fakeCard{stereo}, "", false},
		{"external 7.1", []fakeCard{external}, "Card", false},
		{"external C-Media", []fakeCard{externalCM}, "ICUSBAUDIO7D", false},
		{"onboard", []fakeCard{onboard}, "ICUSBAUDIO7D_1", true},
		{"onboard wins over external", []fakeCard{external, onboard}, "ICUSBAUDIO7D_1", true},
		{"named by the stock udev rule", []fakeCard{{"1", "cmedia8chint", "0d8c:0102", stream71, "1-1.9"}}, "cmedia8chint", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectUSBDAC(fakeSound(t, tt.cards...))
			if tt.want == "" {
				if got != nil {
					t.Fatalf("got %+v, want none", got)
				}
				return
			}
			if got == nil || got.CardID != tt.want || got.Onboard != tt.onboard || got.Channels != 8 {
				t.Fatalf("got %+v, want card %q onboard=%v with 8 channels", got, tt.want, tt.onboard)
			}
		})
	}
	if got := detectUSBDAC(t.TempDir(), t.TempDir()); got != nil {
		t.Errorf("no /proc/asound: got %+v, want none", got)
	}
}
