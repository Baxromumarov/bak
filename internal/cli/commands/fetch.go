package commands

import (
	"fmt"

	"github.com/baxromumarov/bak/internal/cli"
)

// FetchCommand installs the modules named by bak.mod.
type FetchCommand struct {
	svc Service
}

func NewFetchCommand(svc Service) *FetchCommand {
	return &FetchCommand{svc: svc}
}

func (c *FetchCommand) Name() string { return "fetch" }

func (c *FetchCommand) Description() string { return "Install modules recorded by bak.mod" }

func (c *FetchCommand) Run(ctx *cli.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("fetch does not take arguments")
	}
	return c.svc.Fetch(ctx)
}
