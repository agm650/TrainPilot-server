package main

import (
	"context"
	"fmt"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
)

func runSignalProfileConfigurationChecks(ctx context.Context, c *client.Client, add func(string, error)) {
	suffix := fmt.Sprint(time.Now().UnixNano())
	d := model.ATtiny85TargetAProfile()
	d.ID = "conformance-decoder-" + suffix
	_, err := c.CreateSignalDecoderProfile(ctx, d)
	add("administrator creates a decoder profile", err)
	if err == nil {
		defer func() { add("administrator deletes a decoder profile", c.DeleteSignalDecoderProfile(ctx, d.ID)) }()
		_, err = c.SignalDecoderProfile(ctx, d.ID)
		add("administrator reads a decoder profile", err)
		d.AspectCodes["STOP"] = 20
		_, err = c.UpdateSignalDecoderProfile(ctx, d)
		add("administrator updates an unused decoder profile", err)
	}
	p := model.SNCFBAL3WithDarkProfile()
	p.ID = "conformance-signalling-" + suffix
	_, err = c.CreateSignalProfile(ctx, p)
	add("administrator creates a signalling profile", err)
	if err == nil {
		defer func() { add("administrator deletes a signalling profile", c.DeleteSignalProfile(ctx, p.ID)) }()
		_, err = c.SignalProfile(ctx, p.ID)
		add("administrator reads a signalling profile", err)
		p.Name = "Conformance renamed profile"
		_, err = c.UpdateSignalProfile(ctx, p)
		add("administrator updates a signalling profile", err)
	}
}
