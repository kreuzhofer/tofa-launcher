package tofa

import "slices"

// Eligibility uses current reviewed facts. The dated desktop-naming.json
// artifact retains the original provider evidence.
func (registry modelRegistry) desktopNamingUnavailable(models []Model) string {
	info, err := registry.codexMetadata(desktopNamingModel)
	if err != nil || !info.CodexNaming || !slices.Contains(info.Outputs, "text") {
		return "naming model " + desktopNamingModel + " lacks the reviewed naming role or required capabilities; automatic titles are unavailable"
	}
	for _, model := range models {
		if model.ID == desktopNamingModel {
			return ""
		}
	}
	return "naming model " + desktopNamingModel + " is unavailable in this project's catalog; automatic titles are unavailable; no fallback"
}
