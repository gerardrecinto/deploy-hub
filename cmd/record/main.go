// record runs the rollout workflow in Temporal's test environment for a few
// scenarios and writes what happened to a JSON file the web page plays back.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/gerardrecinto/deploy-hub/rollout"
	"go.temporal.io/sdk/testsuite"
)

type scenario struct {
	Name   string            `json:"name"`
	Title  string            `json:"title"`
	About  string            `json:"about"`
	Tags   map[string]string `json:"tagsAfter"`
	Status rollout.Status    `json:"status"`
}

func main() {
	out := "web/public/data/scenarios.json"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	defs := []struct {
		name, title, about string
		setup              func(*rollout.Sim, *testsuite.TestWorkflowEnvironment)
	}{
		{"happy", "Promote with approval", "dev and staging go out on their own. Prod waits for a person, then goes.",
			func(_ *rollout.Sim, e *testsuite.TestWorkflowEnvironment) {
				e.RegisterDelayedCallback(func() { e.SignalWorkflow(rollout.SignalApprove, rollout.Approval{Approve: true, By: "gerard"}) }, 20*time.Minute)
			}},
		{"slow", "Slow rollout, still fine", "dev stays Progressing for three polls, then turns Healthy. The workflow keeps polling on a timer.",
			func(s *rollout.Sim, e *testsuite.TestWorkflowEnvironment) {
				s.SetHealth("dev", "Progressing")
				e.RegisterDelayedCallback(func() { s.SetHealth("dev", "Healthy") }, 50*time.Second)
				e.RegisterDelayedCallback(func() { e.SignalWorkflow(rollout.SignalApprove, rollout.Approval{Approve: true, By: "gerard"}) }, 20*time.Minute)
			}},
		{"degraded", "Staging goes Degraded", "Staging comes up Degraded. Staging and dev are rolled back, newest first. Prod is never touched.",
			func(s *rollout.Sim, _ *testsuite.TestWorkflowEnvironment) { s.SetHealth("staging", "Degraded") }},
		{"rejected", "Approver says no", "Everything before prod is healthy, then the approver rejects. The earlier stages go back to the old tag.",
			func(_ *rollout.Sim, e *testsuite.TestWorkflowEnvironment) {
				e.RegisterDelayedCallback(func() { e.SignalWorkflow(rollout.SignalApprove, rollout.Approval{Approve: false, By: "sam"}) }, 20*time.Minute)
			}},
		{"timeout", "Nobody answers", "The approval timer runs out after an hour. The release unwinds instead of waiting forever.", nil},
	}
	var all []scenario
	for _, d := range defs {
		var ts testsuite.WorkflowTestSuite
		env := ts.NewTestWorkflowEnvironment()
		sim := rollout.NewSim()
		env.RegisterWorkflow(rollout.Rollout)
		env.RegisterActivity(&rollout.Activities{})
		env.OnActivity("Bump", mockAny, mockAny).Return(sim.Bump)
		env.OnActivity("Sync", mockAny, mockAny).Return(sim.Sync)
		env.OnActivity("Health", mockAny, mockAny).Return(sim.Health)
		if d.setup != nil {
			d.setup(sim, env)
		}
		env.ExecuteWorkflow(rollout.Rollout, rollout.Release{
			Service: "hello", Image: "hello", Tag: "v2",
			ApprovalTimeout: time.Hour, HealthPoll: 20 * time.Second,
		})
		if err := env.GetWorkflowError(); err != nil {
			log.Fatalf("%s: %v", d.name, err)
		}
		var st rollout.Status
		if err := env.GetWorkflowResult(&st); err != nil {
			log.Fatalf("%s: %v", d.name, err)
		}
		all = append(all, scenario{d.name, d.title, d.about, sim.Tags, st})
		fmt.Printf("%-9s %-12s %d events\n", d.name, st.State, len(st.Events))
	}
	b, _ := json.MarshalIndent(all, "", "  ")
	if err := os.MkdirAll("web/public/data", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
