package main

import (
	"errors"
	"fmt"

	"example.com/gachiduo/internal/audio"
	"github.com/gen2brain/wasapi"
)

func init() {
	usbOpen = openUSBInput
	usbAbsent = func(id string) bool {
		present, err := captureState(id)
		return err == nil && !present
	}
}

func openUSBInput(id string) (usbInput, error) {
	if !micEndpoint.MatchString(id) {
		return nil, errUSBInput
	}
	// QuadCast S reported a 48 kHz stereo float mix. Prefer that exact
	// format when available. Never retry against the default device.
	mix, err := wasapi.MixFormat(id, wasapi.Capture)
	if err == nil && mix.Rate == audio.Rate && mix.Channels == 2 && mix.Format == wasapi.F32 {
		if stream, e := wasapi.OpenCapture(id, mix); e == nil {
			return &usbStereo{usbInput: stream}, nil
		}
	}
	stream, err := wasapi.OpenCapture(id, wasapi.Config{Rate: audio.Rate, Channels: 1, Format: wasapi.S16})
	if err != nil {
		var hr wasapi.HRESULT
		if errors.As(err, &hr) {
			return nil, fmt.Errorf("%w · 0x%08X", errUSBInput, uint32(hr))
		}
		return nil, errUSBInput
	}
	return stream, nil
}
