package ota

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
)

// online provisions an esp32-devkit on 1.0.0 and marks it connected.
func (f *rfix) online(t *testing.T) string {
	t.Helper()
	id := f.device(t, "esp32-devkit", "1.0.0")
	if err := f.devs.MarkOnline(ctx, f.org, id, "1.0.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *rfix) jobs(t *testing.T, id string) map[string]Job {
	t.Helper()
	js, err := f.r.Jobs(ctx, f.org, id)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Job{}
	for _, j := range js {
		out[j.DeviceID] = j
	}
	return out
}

func (f *rfix) hello(t *testing.T, dev, fw, reset string) {
	t.Helper()
	f.helloUp(t, dev, fw, reset, 0)
}

func (f *rfix) helloUp(t *testing.T, dev, fw, reset string, up uint32) {
	t.Helper()
	if err := f.r.Hello(ctx, devices.Device{ID: dev, OrgID: f.org}, msg.Hello{FW: fw, Reset: reset, Up: up}); err != nil {
		t.Fatal(err)
	}
}

// A hello from a device that has not rebooted since the job was sent does not
// settle the job, even though its reset says ota.
func TestHelloNeedsBootAfterStart(t *testing.T) {
	f := rolloutSetup(t, 50)
	a := f.online(t)
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil || ro.Jobs["sent"] != 1 {
		t.Fatalf("rollout %+v, %v", ro, err)
	}
	j := f.jobs(t, ro.ID)[a]
	if _, err := f.cmds.Ack(ctx, f.org, a, msg.Ack{Ref: j.CommandID, S: msg.StatusOK}); err != nil {
		t.Fatal(err)
	}
	f.helloUp(t, a, "1.0.0", "ota", 3600) // up an hour: booted before the job was sent
	if got := f.jobs(t, ro.ID)[a]; got.Status != "sent" {
		t.Fatalf("hello from an old boot settled the job: %+v", got)
	}
	f.helloUp(t, a, "1.0.0", "ota", 0)
	if got := f.jobs(t, ro.ID)[a]; got.Status != "rolled_back" {
		t.Fatalf("job %+v, want rolled_back", got)
	}
}

// When the ok ack is lost, ota.start expires and the job fails. A later boot
// onto the target version still counts as success.
func TestHelloRecoversExpiredStart(t *testing.T) {
	f := rolloutSetup(t, 50)
	a := f.online(t)
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil || ro.Jobs["sent"] != 1 {
		t.Fatalf("rollout %+v, %v", ro, err)
	}
	j := f.jobs(t, ro.ID)[a]
	if _, err := f.s.pool.Exec(ctx, `UPDATE commands SET exp = now() - interval '1 second' WHERE id = $1`, j.CommandID); err != nil {
		t.Fatal(err)
	}
	if err := f.r.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.jobs(t, ro.ID)[a]; got.Status != "failed" || got.Reason != "expired" {
		t.Fatalf("job %+v, want failed expired", got)
	}
	f.helloUp(t, a, "1.1.0", "power_on", 3600) // no reboot since the job was sent
	if got := f.jobs(t, ro.ID)[a]; got.Status != "failed" {
		t.Fatalf("hello without a reboot changed the expired job: %+v", got)
	}
	f.helloUp(t, a, "1.1.0", "ota", 0)
	if got := f.jobs(t, ro.ID)[a]; got.Status != "succeeded" || got.Reason != "" {
		t.Fatalf("job %+v, want succeeded", got)
	}
}

func TestRolloutRespectsLimitAndTracksResults(t *testing.T) {
	f := rolloutSetup(t, 1)
	a, b := f.online(t), f.online(t)
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	if ro.Jobs["sent"] != 1 || ro.Jobs["queued"] != 1 {
		t.Fatalf("jobs %v, want one sent (ota.max_concurrent 1) and one queued", ro.Jobs)
	}
	first, second := a, b
	if f.jobs(t, ro.ID)[a].Status != "sent" {
		first, second = b, a
	}
	j := f.jobs(t, ro.ID)[first]
	c, err := f.cmds.Get(ctx, f.org, j.CommandID)
	if err != nil {
		t.Fatal(err)
	}
	var args StartArgs
	if err := json.Unmarshal(c.Args, &args); err != nil {
		t.Fatal(err)
	}
	if c.Name != "ota.start" || args.URL != "https://iot.example.com/v1/device/firmware/"+f.fw.ID ||
		args.Ver != "1.1.0" || args.Size != f.fw.Size || args.SHA256 != f.fw.SHA256 ||
		args.Sig != base64.StdEncoding.EncodeToString(f.fw.Signature) {
		t.Fatalf("command %s %+v", c.Name, args)
	}

	if _, err := f.cmds.Ack(ctx, f.org, first, msg.Ack{Ref: j.CommandID, S: msg.StatusOK}); err != nil {
		t.Fatal(err)
	}
	f.hello(t, first, "1.1.0", "ota")
	if got := f.jobs(t, ro.ID)[first]; got.Status != "succeeded" || got.FinishedAt == nil {
		t.Fatalf("first job %+v, want succeeded", got)
	}
	if err := f.r.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	j = f.jobs(t, ro.ID)[second]
	if j.Status != "sent" {
		t.Fatalf("second job %+v, want sent once a slot is free", j)
	}
	if _, err := f.cmds.Ack(ctx, f.org, second, msg.Ack{Ref: j.CommandID, S: msg.StatusOK}); err != nil {
		t.Fatal(err)
	}
	f.hello(t, second, "1.0.0", "power_on") // a reconnect, not a reboot into the image
	if got := f.jobs(t, ro.ID)[second]; got.Status != "sent" {
		t.Fatalf("plain reconnect changed the job: %+v", got)
	}
	f.hello(t, second, "1.0.0", "ota")
	if got := f.jobs(t, ro.ID)[second]; got.Status != "rolled_back" || got.Reason != "reverted to 1.0.0" {
		t.Fatalf("second job %+v, want rolled_back", got)
	}
	done, err := f.r.Get(ctx, f.org, ro.ID)
	if err != nil || done.Status != "done" || done.Jobs["succeeded"] != 1 || done.Jobs["rolled_back"] != 1 {
		t.Fatalf("rollout %+v, %v", done, err)
	}
}

func TestTickFailsRefusedAndLateJobs(t *testing.T) {
	f := rolloutSetup(t, 50)
	a, b := f.online(t), f.online(t)
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil || ro.Jobs["sent"] != 2 {
		t.Fatalf("rollout %+v, %v", ro, err)
	}
	ja := f.jobs(t, ro.ID)[a]
	if _, err := f.cmds.Ack(ctx, f.org, a, msg.Ack{Ref: ja.CommandID, S: msg.StatusRejected, R: msg.ReasonBusy}); err != nil {
		t.Fatal(err)
	}
	f.r.deadline = -time.Second // every sent job is late
	if err := f.r.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	js := f.jobs(t, ro.ID)
	if js[a].Status != "failed" || js[a].Reason != "rejected: busy" {
		t.Fatalf("refused job %+v", js[a])
	}
	if js[b].Status != "failed" || js[b].Reason != "timeout" {
		t.Fatalf("late job %+v", js[b])
	}
	if done, _ := f.r.Get(ctx, f.org, ro.ID); done.Status != "done" {
		t.Fatalf("rollout %+v, want done", done)
	}
	var nilR *Rollouts
	if err := nilR.Hello(ctx, devices.Device{}, msg.Hello{}); err != nil {
		t.Fatalf("nil Rollouts: %v", err)
	}
}

// A cancelled job must not start when Tick runs after the cancel.
func TestCancelThenTickKeepsJobCancelled(t *testing.T) {
	f := rolloutSetup(t, 50)
	a := f.device(t, "esp32-devkit", "1.0.0") // offline: the job stays queued
	ro, err := f.r.Create(ctx, f.org, f.fw.ID, nil, "test")
	if err != nil || ro.Jobs["queued"] != 1 {
		t.Fatalf("rollout %+v, %v", ro, err)
	}
	if _, err := f.r.Cancel(ctx, f.org, ro.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if err := f.devs.MarkOnline(ctx, f.org, a, "1.0.0", 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.r.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if j := f.jobs(t, ro.ID)[a]; j.Status != "cancelled" || j.CommandID != "" {
		t.Fatalf("job after cancel and tick: %+v, want cancelled with no command", j)
	}
}
