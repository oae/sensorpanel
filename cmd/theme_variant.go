package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/oae/sensorpanel/pkg/config"
	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/theme"
	"github.com/spf13/cobra"
)

// loadNativeDefinition reads a theme's native definition and applies the
// variant the user chose for it (override wins over the saved choice). Themes
// without variants come back as they are.
func loadNativeDefinition(t *theme.Theme, override string) (*nativerender.Theme, error) {
	def, err := nativerender.Load(t.NativePath())
	if err != nil {
		return nil, err
	}
	if def.Variants == nil {
		if override != "" {
			return nil, fmt.Errorf("theme %q has no variants", t.Name)
		}
		return def, nil
	}
	if err := def.Validate(); err != nil {
		return nil, fmt.Errorf("validate native theme '%s': %w", t.Name, err)
	}
	if override != "" && !def.HasVariant(override) {
		return nil, fmt.Errorf("theme %q has no variant %q (available: %s)",
			t.Name, override, strings.Join(def.VariantIDs(), ", "))
	}
	choice := override
	if choice == "" {
		// An unreadable config just means the default variant.
		choice, _ = config.GetThemeVariant(t.Name)
	}
	if _, err := def.ApplyVariant(choice); err != nil {
		return nil, err
	}
	return def, nil
}

var themeVariantCmd = &cobra.Command{
	Use:   "variant [theme] [name]",
	Short: "List or choose a theme's art variant",
	Long: `Some themes ship alternative art, such as another character. Without a name,
list the theme's variants and mark the selected one. With a name, save the
choice.

The theme defaults to the selected one. A single argument is read as a theme
name first; if no such theme exists it is read as a variant of the selected
theme, so 'sensorpanel theme variant wanderer' works for the active theme.

A running dashboard switches at once; otherwise the choice is used the next
time 'sensorpanel run' starts.`,
	Args: cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		themeName, variant := "", ""
		switch len(args) {
		case 2:
			themeName, variant = args[0], args[1]
		case 1:
			if _, err := theme.Load(args[0]); err == nil {
				themeName = args[0]
			} else {
				variant = args[0]
			}
		}
		if themeName == "" {
			themeName, _ = config.GetTheme()
		}
		if themeName == "" {
			return fmt.Errorf("no theme specified and no theme selected in config")
		}
		t, err := theme.Load(themeName)
		if err != nil {
			return err
		}
		if !t.HasNative {
			return fmt.Errorf("theme %q has no native.theme.json", themeName)
		}
		def, err := nativerender.Load(t.NativePath())
		if err != nil {
			return err
		}
		if def.Variants == nil {
			return fmt.Errorf("theme %q has no variants", themeName)
		}
		if err := def.Validate(); err != nil {
			return err
		}
		if variant == "" {
			return printVariants(cmd, themeName, def)
		}
		if !def.HasVariant(variant) {
			return fmt.Errorf("theme %q has no variant %q (available: %s)",
				themeName, variant, strings.Join(def.VariantIDs(), ", "))
		}
		return saveVariant(cmd, themeName, variant)
	},
}

func printVariants(cmd *cobra.Command, themeName string, def *nativerender.Theme) error {
	saved, _ := config.GetThemeVariant(themeName)
	selected := saved
	note := ""
	if saved != "" && !def.HasVariant(saved) {
		note = fmt.Sprintf("saved choice %q no longer exists; using the default", saved)
	}
	if selected == "" || !def.HasVariant(selected) {
		selected = def.Variants.Default
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Variants of %s:\n", themeName)
	for _, id := range def.VariantIDs() {
		mark, suffix := " ", ""
		if id == selected {
			mark = "*"
		}
		if id == def.Variants.Default {
			suffix = " (default)"
		}
		label := def.Variants.Options[id].Label
		if label == "" {
			label = id
		}
		fmt.Fprintf(out, "  %s %-12s %s%s\n", mark, id, label, suffix)
	}
	if note != "" {
		fmt.Fprintf(out, "Note: %s\n", note)
	}
	return nil
}

// saveVariant stores the choice and, if the dashboard is running, has it pick
// the choice up through the management API.
func saveVariant(cmd *cobra.Command, themeName, variant string) error {
	out := cmd.OutOrStdout()
	if err := config.SetThemeVariant(themeName, variant); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	fmt.Fprintf(out, "Selected variant %q of theme %s\n", variant, themeName)
	if err := applyConfigToDashboard(); err != nil {
		fmt.Fprintf(out, "Dashboard not updated (%v); restart 'sensorpanel run' or the service to use it.\n", err)
	} else {
		fmt.Fprintln(out, "The running dashboard switched to it.")
	}
	return nil
}

// applyConfigToDashboard pushes the saved config to a running dashboard so it
// reloads what changed.
func applyConfigToDashboard() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	body, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = managementRequest(http.MethodPut, "/api/v1/config", body)
	return err
}

func init() {
	themeCmd.AddCommand(themeVariantCmd)
	themeSnapshotNativeCmd.Flags().StringVar(&themeSnapshotVariant, "variant", "", "Theme variant to draw (default: the saved choice)")
}
