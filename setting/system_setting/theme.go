package system_setting

import (
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

type ThemeSettings struct {
	Frontend string `json:"frontend"`
}

var themeSettings = ThemeSettings{
	Frontend: resolveInitialFrontendTheme(os.Getenv("CUSTOM_FRONTEND_THEME")),
}

func resolveInitialFrontendTheme(value string) string {
	theme := strings.ToLower(strings.TrimSpace(value))
	if theme == "default" || theme == "classic" {
		return theme
	}
	return "classic"
}

func init() {
	config.GlobalConfig.Register("theme", &themeSettings)
	syncThemeToCommon()
}

func syncThemeToCommon() {
	common.SetTheme(themeSettings.Frontend)
}

func GetThemeSettings() *ThemeSettings {
	return &themeSettings
}

// UpdateAndSyncTheme syncs the theme config to common after DB load.
func UpdateAndSyncTheme() {
	syncThemeToCommon()
}

// ApplyDeploymentTheme keeps an explicit deployment frontend selection in
// effect after stored options are loaded. With no override, database behavior
// remains unchanged.
func ApplyDeploymentTheme() {
	value := strings.TrimSpace(os.Getenv("CUSTOM_FRONTEND_THEME"))
	if value == "" {
		return
	}
	themeSettings.Frontend = resolveInitialFrontendTheme(value)
	syncThemeToCommon()
}
