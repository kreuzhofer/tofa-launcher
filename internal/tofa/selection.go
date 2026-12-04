package tofa

import (
	_ "embed"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
)

//go:embed assets/model-verification.json
var verificationSnapshot []byte

// A record approves a complete role combination; evidence for a main or a
// Guardian in another launch does not transfer to this selection.
func selectionStatus(target, route, main, guardian string) (string, error) {
	var snapshot struct {
		Records []struct {
			Target, Route, Main, Guardian, Status, Evidence string
			Platforms                                       []string
		}
	}
	if err := json.Unmarshal(verificationSnapshot, &snapshot); err != nil || snapshot.Records == nil {
		return "", errors.New("invalid bundled model verification records")
	}
	for _, record := range snapshot.Records {
		if record.Evidence == "" || (record.Status != "supported" && record.Status != "experimental") {
			return "", errors.New("invalid bundled model verification record")
		}
		if record.Target == target && record.Route == route && record.Main == main && record.Guardian == guardian && record.Status == "supported" {
			if len(record.Platforms) > 0 && !slices.Contains(record.Platforms, runtime.GOOS+"/"+runtime.GOARCH) {
				continue
			}
			return "supported", nil
		}
	}
	return "experimental (unverified)", nil
}
