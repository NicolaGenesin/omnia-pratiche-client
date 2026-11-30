package praticademo

import "errors"

// License exposes the complete upstream license and the modification notice
// without extracting or running any component.
func License() (string, error) {
	if embeddedLicense == "" {
		return "", errors.New("embedded_uia_unavailable")
	}
	return "Omnia Step 2 embeds Vercel Labs agent-desktop v1.3.1.\n" +
		"Modified in Omnia: Windows UI Automation automatic focus disabled (upstream PR #613).\n" +
		"Source: https://github.com/vercel-labs/agent-desktop/tree/b0b7277bea09b770ef9d1fb45aad667bc432cd57\n" +
		"Patch: https://github.com/NicolaGenesin/omnia-pratiche-client/blob/main/windows/agent-desktop-no-autofocus.patch\n\n" +
		embeddedLicense + "\n" + embeddedNotice, nil
}
