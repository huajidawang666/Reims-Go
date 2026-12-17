package vmstart

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/Nwflower/reims-go/internal/host"
	"github.com/Nwflower/reims-go/internal/networkmsg"
)

func hasStreamBackend(help []byte) bool {
	return slices.Contains(strings.Fields(string(help)), "stream")
}

// CheckStream probes the actual executable, including its launch environment.
// Existing guests reconnect without another launch probe.
func CheckStream(ctx context.Context, exe string, env []string) error {
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, exe, "-netdev", "help")
	host.HideConsole(cmd)
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err != nil || !hasStreamBackend(output) {
		return networkmsg.Error("stream_unavailable", err)
	}
	return nil
}
