// Copyright IBM Corp. 2019, 2026
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/nomad/ci"
	"github.com/hashicorp/nomad/helper/uuid"
	"github.com/hashicorp/nomad/plugins/drivers"
	dtestutil "github.com/hashicorp/nomad/plugins/drivers/testutils"
	"github.com/shoenig/test/must"
)

func startExitDetectionTask(t *testing.T, script string) (*dtestutil.DriverHarness, *drivers.TaskConfig, *drivers.TaskHandle) {
	t.Helper()
	taskCfg := newTaskConfig("", []string{"sh", "-c", script})
	task := &drivers.TaskConfig{
		ID:        uuid.Generate(),
		Name:      "exit_detection",
		AllocID:   uuid.Generate(),
		Resources: createBasicResources(),
	}
	must.NoError(t, task.EncodeConcreteDriverConfig(&taskCfg))

	d := podmanDriverHarness(t, nil)
	t.Cleanup(d.MkAllocDir(task, true))
	handle, _, err := d.StartTask(task)
	must.NoError(t, err)
	t.Cleanup(func() { _ = d.DestroyTask(task.ID, true) })
	must.NoError(t, d.WaitUntilStarted(task.ID, 5*time.Second))
	return d, task, handle
}

// A container in podman's "stopping" state is still running, its exit code must
// not be collected before the graceful shutdown is done.
func TestPodmanDriver_ExitCode_GracefulStop(t *testing.T) {
	ci.Parallel(t)

	for name, tc := range map[string]struct {
		script   string
		timeout  time.Duration
		expected int
	}{
		"slow shutdown": {"trap 'sleep 4; exit 3' TERM; while :; do sleep 0.1; done", 20 * time.Second, 3},
		"killed":        {"trap '' TERM; while :; do sleep 0.1; done", 4 * time.Second, 137},
	} {
		t.Run(name, func(t *testing.T) {
			d, task, _ := startExitDetectionTask(t, tc.script)
			ch, err := d.WaitTask(context.Background(), task.ID)
			must.NoError(t, err)
			time.Sleep(time.Second) // let the shell install its trap

			start := time.Now()
			stopErr := make(chan error, 1)
			go func() { stopErr <- d.StopTask(task.ID, tc.timeout, "SIGTERM") }()

			select {
			case res := <-ch:
				must.NoError(t, res.Err)
				must.Eq(t, tc.expected, res.ExitCode)
				must.Greater(t, 3*time.Second, time.Since(start))
			case <-time.After(30 * time.Second):
				t.Fatal("timeout waiting for the task to exit")
			}
			must.NoError(t, <-stopErr)
		})
	}
}

// The exit result of a container which terminated while the driver was not
// running must survive the recovery.
func TestPodmanDriver_ExitCode_RecoverExited(t *testing.T) {
	ci.Parallel(t)

	for name, expected := range map[string]int{"success": 0, "failure": 42} {
		t.Run(name, func(t *testing.T) {
			script := "sleep 2; exit 0"
			if expected != 0 {
				script = "sleep 2; exit 42"
			}
			d, task, handle := startExitDetectionTask(t, script)
			d.Kill()
			time.Sleep(4 * time.Second)

			recovered := podmanDriverHarness(t, nil)
			defer recovered.Kill()
			must.NoError(t, recovered.RecoverTask(handle))
			defer func() { _ = recovered.DestroyTask(task.ID, true) }()

			ch, err := recovered.WaitTask(context.Background(), task.ID)
			must.NoError(t, err)
			select {
			case res := <-ch:
				must.NoError(t, res.Err)
				must.Eq(t, expected, res.ExitCode)
			case <-time.After(10 * time.Second):
				t.Fatal("timeout waiting for the exit result")
			}
		})
	}
}
