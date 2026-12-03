package tofa

import (
	"encoding/json"
	"errors"
	"fmt"
)

func (inventory modelInventory) admitCLIRequest(body []byte, main string) error {
	payload, err := routingObject(body)
	if err != nil {
		return err
	}
	var model string
	if json.Unmarshal(payload["model"], &model) != nil || !validText(model, 512) {
		return errors.New("request requires a valid model ID")
	}
	role, selected := "main", main
	_, _, _, review := approvalReviewFormat(payload)
	var metadata map[string]json.RawMessage
	if raw := payload["client_metadata"]; len(raw) > 0 && string(raw) != "null" {
		metadata, err = routingObject(raw)
		if err != nil {
			return err
		}
	}
	var subagent string
	if raw, ok := metadata["x-openai-subagent"]; ok && json.Unmarshal(raw, &subagent) != nil {
		return errors.New("invalid request role metadata")
	}
	if review || subagent == "guardian" || isApprovalReviewCandidate(payload) {
		if !review {
			return errors.New("unsupported Guardian review contract")
		}
		if err := uniqueReviewJSON(body, 0); err != nil {
			return err
		}
		role, selected = "Guardian", inventory.guardian
	}
	if model == selected {
		return nil
	}
	if _, err := inventory.require(role, model); err != nil {
		return err
	}
	return fmt.Errorf("%s model %s was not selected for this launch", role, model)
}
