package main

import (
	"errors"
	"flag"
	"github.com/agm650/TrainPilot-server/internal/backup"
)

func backupCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: dccd backup create|restore [options]")
	}
	fs := flag.NewFlagSet("backup "+args[0], flag.ContinueOnError)
	cfg := fs.String("config", "", "configuration of the stopped installation")
	output := fs.String("output", "", "new backup file; never overwritten")
	input := fs.String("input", "", "backup archive to restore")
	destination := fs.String("destination", "", "new, isolated restore directory; must not exist")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected backup arguments")
	}
	switch args[0] {
	case "create":
		if *cfg == "" || *output == "" {
			return errors.New("--config and --output are required")
		}
		return backup.Create(*cfg, *output)
	case "restore":
		if *input == "" || *destination == "" {
			return errors.New("--input and --destination are required")
		}
		return backup.Restore(*input, *destination)
	default:
		return errors.New("unknown backup command")
	}
}
