package i18n

import "golang.org/x/sys/windows"

// Preferred selects the first supported display language of the current
// user, independently of the regional date and number formatting settings.
func Preferred() string {
	names, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if locale := Match(names...); locale != "" {
		return locale
	}
	return "en-US"
}
