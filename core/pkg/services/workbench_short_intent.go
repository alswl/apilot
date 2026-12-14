package services

import (
	"context"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/integrations"
)

const (
	intentFinished  = "The work is finished; update this task."
	intentRemaining = "There is still work left; update this task."
)

// This small input vocabulary is the outbound text allowlist. Its state
// mapping is used locally to reject conflicting model actions, never as input
// to Pi. The Provider receives the user's sentence and the observed state.
func workbenchIntentState(sentence string) string {
	switch sentence {
	case intentFinished:
		return "done"
	case intentRemaining:
		return "open"
	default:
		return ""
	}
}

func workbenchIntentOptions(question string) *common.WorkbenchIntentQuestion {
	return &common.WorkbenchIntentQuestion{Question: question, Options: []string{intentFinished, intentRemaining, "Cancel"}}
}

func setWorkbenchIntentQuestion(run *common.WorkbenchBYOKRun, question *common.WorkbenchIntentQuestion) {
	run.Status, run.Code, run.Question = "needs_input", "intent_clarification", question
}

func (s *Service) prepareWorkbenchShortIntent(input common.WorkbenchBYOKRunInput) (workbenchBYOKIntent, error) {
	intent := workbenchBYOKIntent{input: input}
	switch {
	case input.DelegationID == "" || input.ObjectID == "":
		intent.question = &common.WorkbenchIntentQuestion{Question: "Which authorized Obsidian task should this intent apply to?", Options: []string{"Select one authorized task", "Cancel"}}
	case workbenchIntentState(input.Intent) == "":
		intent.question = workbenchIntentOptions("Should the task be completed or reopened?")
	default:
		facts, err := s.byokTaskFacts(input)
		if err != nil {
			switch common.ProtocolError(err).Code {
			case "STALE_REVISION", "NOT_FOUND":
				intent.question = &common.WorkbenchIntentQuestion{Question: "What is the task's current verified state?", Options: []string{"Refresh the selected task", "Select one authorized task", "Cancel"}}
				return intent, nil
			default:
				return intent, err
			}
		}
		intent.facts = facts
	}
	return intent, nil
}

func (s *Service) finishWorkbenchShortIntent(ctx context.Context, run *common.WorkbenchBYOKRun, output string, intent workbenchBYOKIntent) {
	var state string
	switch output {
	case "complete":
		state = "done"
	case "reopen":
		state = "open"
	case "clarify":
		setWorkbenchIntentQuestion(run, workbenchIntentOptions("The proposed action is unclear. What should happen to the task?"))
		return
	default:
		run.Code = string(integrations.BYOKInvalidResponse)
		return
	}
	if state != workbenchIntentState(intent.input.Intent) || state == intent.facts.State {
		setWorkbenchIntentQuestion(run, workbenchIntentOptions("The proposed action conflicts with the stated intent. Which action is intended?"))
		return
	}
	current, err := s.byokTaskFacts(intent.input)
	if err != nil || current != intent.facts {
		setWorkbenchIntentQuestion(run, &common.WorkbenchIntentQuestion{Question: "The task facts or access changed during inference. What should be reviewed?", Options: []string{"Refresh the selected task", "Select one authorized task", "Cancel"}})
		return
	}
	id := "byok-" + run.ID
	boundary := &agentControlIntentBoundary{connectionID: current.ConnectionID, targetVersion: current.targetVersion, connectionVersion: current.connectionVersion, audit: run.Audit}
	actions := []common.WorkbenchAgentStateAction{{ObjectID: intent.input.ObjectID, State: state}}
	_, err = s.proposeWorkbenchAgentControl(ctx, intent.input.DelegationID, id, actions, "", false, "Interpreted short intent", boundary)
	if err != nil {
		if common.ProtocolError(err).Code == "STALE_REVISION" {
			setWorkbenchIntentQuestion(run, &common.WorkbenchIntentQuestion{Question: "The source changed before operation review.", Options: []string{"Refresh the selected task", "Cancel"}})
			return
		}
		run.Code = "proposal_rejected"
		return
	}
	run.Status, run.ProposalID = "succeeded", id
}
