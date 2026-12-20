// Package cmd implements SensorPanel's command-line interface.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/oae/sensorpanel/pkg/browser"
	"github.com/oae/sensorpanel/pkg/config"
	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/paths"
	"github.com/oae/sensorpanel/pkg/sensors"
	"github.com/oae/sensorpanel/pkg/theme"
	"github.com/spf13/cobra"
)

var themeCmd = &cobra.Command{
	Use:   "theme",
	Short: "Manage display themes",
	Long: `Commands for creating, listing, and selecting themes.

A theme is a directory that can hold a native definition (native.theme.json,
drawn by the built-in Go renderer, no browser needed), a web build (dist/,
React/HTML/CSS rendered by headless Chrome), or both. 'sensorpanel run' picks
the native renderer when native.theme.json exists; override it with
--renderer native|chrome.

Installed themes live in the sensorpanel data directory (see 'theme path',
~/.local/share/sensorpanel/themes/ by default). Themes bundled with
sensorpanel are installed there the first time they are selected or used.`,
}

var themeListCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed and bundled themes",
	RunE: func(cmd *cobra.Command, args []string) error {
		themes, err := theme.List()
		if err != nil {
			return fmt.Errorf("failed to list themes: %w", err)
		}

		// Get current theme from config
		currentTheme, _ := config.GetTheme()

		bundled := theme.BundledNotInstalled()
		if len(themes) == 0 && len(bundled) == 0 {
			fmt.Println("No themes installed.")
			fmt.Println("Use 'sensorpanel theme create <name>' to create one.")
			return nil
		}

		if len(themes) > 0 {
			fmt.Println("=== Installed Themes ===")
			for _, t := range themes {
				marker := "  "
				if t.Name == currentTheme {
					marker = "* "
				}
				status := ""
				switch {
				case t.HasNative && t.HasDist:
					status = " (native, web)"
				case t.HasNative:
					status = " (native)"
				case t.HasDist:
					status = " (web)"
				default:
					status = " (web, not built)"
				}
				fmt.Printf("%s%s - %s%s\n", marker, t.Name, t.Metadata.Description, status)
			}
			fmt.Println()
		}
		if len(bundled) > 0 {
			fmt.Println("=== Bundled Themes (installed on first select) ===")
			for _, name := range bundled {
				marker := "  "
				if name == currentTheme {
					marker = "* "
				}
				fmt.Printf("%s%s (bundled)\n", marker, name)
			}
			fmt.Println()
		}
		fmt.Println("* = active theme")

		return nil
	},
}

var themeCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Create a new web theme from template",
	Long: `Create a new web (React + TypeScript) theme, rendered by headless Chrome.

This creates a new theme directory with:
  - package.json   - Theme metadata and dependencies
  - src/           - React source files
  - lib/sensorpanel/ - Sensor SDK (hooks and WebSocket client)
  - dist/          - Pre-built output (works immediately)
  - vite.config.ts - Build configuration

You can customize the theme by editing files in src/ and running 'npm run build'.
For a native theme (no browser), add a native.theme.json; see the README.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]

		fmt.Printf("Creating theme '%s'...\n", name)
		t, err := theme.Create(name)
		if err != nil {
			if err == theme.ErrThemeExists {
				return fmt.Errorf("theme '%s' already exists", name)
			}
			return err
		}

		fmt.Printf("Theme created at: %s\n", t.Path)
		fmt.Println()
		fmt.Println("The theme is ready to use with the pre-built template.")
		fmt.Println()
		fmt.Println("To customize:")
		fmt.Printf("  cd %s\n", t.Path)
		fmt.Println("  npm install      # Install dependencies")
		fmt.Println("  npm run dev      # Start development server")
		fmt.Println("  npm run build    # Build for production")
		fmt.Println()
		fmt.Printf("To use this theme: sensorpanel theme select %s\n", name)

		return nil
	},
}

var themeSelectCmd = &cobra.Command{
	Use:   "select <name>",
	Short: "Select a theme to use",
	Long: `Select the theme used by 'sensorpanel run'.

A bundled theme that is not installed yet is installed first.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]

		// Verify theme exists
		t, err := theme.Load(name)
		if err != nil {
			if err == theme.ErrThemeNotFound {
				return fmt.Errorf("theme '%s' not found (use 'theme list' to see available themes)", name)
			}
			return err
		}

		if !t.HasDist && !t.HasNative {
			fmt.Printf("Warning: Theme '%s' has not been built.\n", name)
			fmt.Printf("Run 'cd %s && npm run build' first.\n", t.Path)
		}

		if err := config.SetTheme(name); err != nil {
			return fmt.Errorf("failed to save config: %w", err)
		}

		fmt.Printf("Selected theme: %s\n", name)
		return nil
	},
}

var themePreviewCmd = &cobra.Command{
	Use:   "preview [name]",
	Short: "Preview a web theme in the browser",
	Long: `Open a theme's web build (dist/) in the default web browser for preview.

Native themes have no web build; use 'theme snapshot-native' for those.

If no name is provided, previews the currently selected theme.
The preview shows mock sensor data that updates in real-time.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var themeName string
		if len(args) > 0 {
			themeName = args[0]
		} else {
			var err error
			themeName, err = config.GetTheme()
			if err != nil || themeName == "" {
				return fmt.Errorf("no theme specified and no theme selected in config")
			}
		}

		t, err := theme.Load(themeName)
		if err != nil {
			return fmt.Errorf("failed to load theme: %w", err)
		}

		if !t.HasDist {
			return fmt.Errorf("theme '%s' not built - run 'npm run build' in theme directory", themeName)
		}

		// Open in browser
		indexPath := t.IndexPath()
		url := "file://" + indexPath

		fmt.Printf("Opening theme preview: %s\n", url)
		return openBrowser(url)
	},
}

var themeDeleteCmd = &cobra.Command{
	Use:   "delete <name>",
	Short: "Delete a theme",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]

		// Check if it's the active theme
		currentTheme, _ := config.GetTheme()
		if currentTheme == name {
			fmt.Println("Warning: Deleting the currently active theme.")
			fmt.Println("Run 'sensorpanel theme select <other>' to select another theme.")
		}

		if err := theme.Delete(name); err != nil {
			return err
		}

		// Clear from config if it was active
		if currentTheme == name {
			config.SetTheme("")
		}

		fmt.Printf("Deleted theme: %s\n", name)
		return nil
	},
}

var themePathCmd = &cobra.Command{
	Use:   "path",
	Short: "Show theme directory path",
	RunE: func(cmd *cobra.Command, args []string) error {
		themesDir, err := paths.ThemesDir()
		if err != nil {
			return err
		}
		fmt.Println(themesDir)
		return nil
	},
}

var (
	themeSnapshotNativeOutput string
	themeSnapshotOptions      nativeSnapshotOptions
	themeSnapshotTime         string
	themeSnapshotVariant      string
)

var themeSnapshotNativeCmd = &cobra.Command{
	Use:   "snapshot-native [name]",
	Short: "Render a native theme snapshot to PNG",
	Long: `Render one frame of a native theme (native.theme.json) with live sensor
data to a PNG file, without a display attached. Defaults to the selected theme.

To check a theme without a running dashboard, feed it data:
  --data file.json      provider data (cpu, nvidia_gpu, ...) to use instead of
                        the live sensors; may also set "activity" values
  --external file.json  a document as pushed by 'sensorpanel external push'
  --idle                draw the idle screen (the theme's "idle" layout, or the
                        monochrome low-power dashboard)
  --time RFC3339        the clock of the frame, e.g. 2026-12-15T20:30:00+03:00
  --demo-history        fill chart history with a made-up curve
  --live                show what the running dashboard shows: its saved chart
                        history and the external data pushed to it
  --clip id             lay a frame of a clip over the background: frame
                        --clip-frame (from 0) of the clip started at loop frame
                        --clip-start (default: its first start)
  --talking             set external.talking and show the theme's track for it,
                        at loop frame --clip-frame if given`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		themeName := ""
		if len(args) > 0 {
			themeName = args[0]
		} else {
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
		nativeTheme, err := loadNativeDefinition(t, themeSnapshotVariant)
		if err != nil {
			return err
		}
		width, height := nativeTheme.Width, nativeTheme.Height
		if width <= 0 {
			width = 480
		}
		if height <= 0 {
			height = 320
		}
		render := nativerender.New(nativeTheme, width, height)
		if err := render.LoadBackgroundSequence(t.Path); err != nil {
			fmt.Printf("Warning: failed to load native background sequence: %v\n", err)
		}
		if err := render.LoadClips(t.Path); err != nil {
			fmt.Printf("Warning: failed to load clips: %v\n", err)
		}
		if err := render.LoadAssets(t.Path); err != nil {
			fmt.Printf("Warning: failed to load native assets: %v\n", err)
		}
		defer render.Close()
		options := themeSnapshotOptions
		options.At = time.Now()
		if !cmd.Flags().Changed("clip-start") {
			options.ClipStart = -1
		}
		if !cmd.Flags().Changed("clip-frame") {
			options.ClipFrame = -1
		}
		if themeSnapshotTime != "" {
			parsed, err := time.Parse(time.RFC3339, themeSnapshotTime)
			if err != nil {
				return fmt.Errorf("--time: %w", err)
			}
			options.At = parsed
		}
		var live map[string]interface{}
		if options.DataFn == "" {
			collector := sensors.NewCollector(&sensors.Config{})
			collector.CollectAll()
			time.Sleep(100 * time.Millisecond)
			live = collector.CollectAll()
		}
		if options.Live && !options.DemoHistory {
			if path := historyPath(t.Name); path != "" {
				if err := render.LoadHistory(path, options.At); err != nil && !errors.Is(err, os.ErrNotExist) {
					fmt.Printf("Warning: could not read saved chart history: %v\n", err)
				}
			}
		}
		data, err := snapshotData(live, options)
		if err != nil {
			return err
		}
		if options.Idle && render.HasSleep() {
			// The sleep scene is the active dashboard over the sleep loop.
			if options.Clip != "" || options.Talking {
				return errors.New("clips are part of the active dashboard, not of the idle screen")
			}
			sleep, err := render.NewSleepRenderer()
			if err != nil {
				return err
			}
			defer sleep.Close()
			if err := sleep.LoadBackgroundSequence(t.Path); err != nil {
				return fmt.Errorf("load sleep background: %w", err)
			}
			if err := sleep.LoadAssets(t.Path); err != nil {
				return fmt.Errorf("load sleep assets: %w", err)
			}
			render, options.Idle = sleep, false
		}
		img, err := renderNativeSnapshot(render, data, options)
		if err != nil {
			return err
		}

		file, err := os.Create(themeSnapshotNativeOutput)
		if err != nil {
			return err
		}
		defer file.Close()
		if err := png.Encode(file, img); err != nil {
			return err
		}
		fmt.Printf("Wrote native snapshot: %s\n", themeSnapshotNativeOutput)
		return nil
	},
}

var (
	themeDevNoBrowser bool
	themeDevInterval  float64
	themeDevOpts      []string
)

var themeDevCmd = &cobra.Command{
	Use:   "dev [name]",
	Short: "Start web theme development server with live sensor data",
	Long: `Start a complete theme development environment with one command.

This automatically:
  1. Detects your package manager (npm/yarn/pnpm/bun)
  2. Installs dependencies if needed
  3. Starts a WebSocket server for live sensor data
  4. Starts the Vite dev server with HMR
  5. Opens your browser to the theme

The sensor data will be broadcast via WebSocket and your theme will update in real-time.
Press Ctrl+C to stop all servers.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var themeName string
		if len(args) > 0 {
			themeName = args[0]
		} else {
			// Use current theme from config
			themeName, _ = config.GetTheme()
		}

		if themeName == "" {
			return fmt.Errorf("no theme specified and no theme selected in config\nUse: sensorpanel theme dev <name>")
		}

		// Load theme to get path
		t, err := theme.Load(themeName)
		if err != nil {
			if err == theme.ErrThemeNotFound {
				return fmt.Errorf("theme '%s' not found (use 'theme list' to see available themes)", themeName)
			}
			return fmt.Errorf("failed to load theme '%s': %w", themeName, err)
		}

		fmt.Printf("Starting development server for theme: %s\n", themeName)
		fmt.Printf("Theme path: %s\n\n", t.Path)

		// Load sensor options from config file first
		var sensorOptions map[string]interface{}
		if cfg, err := config.Load(); err == nil && cfg.SensorOptions != nil {
			sensorOptions = make(map[string]interface{})
			for k, v := range cfg.SensorOptions {
				sensorOptions[k] = v
			}
		}

		// Override with --opt flags if provided
		if len(themeDevOpts) > 0 {
			if sensorOptions == nil {
				sensorOptions = make(map[string]interface{})
			}
			for _, opt := range themeDevOpts {
				key, value, ok := strings.Cut(opt, "=")
				if !ok {
					return fmt.Errorf("invalid option format %q (expected key=value)", opt)
				}
				// If value contains commas, treat it as a string slice
				if strings.Contains(value, ",") {
					sensorOptions[key] = strings.Split(value, ",")
				} else {
					sensorOptions[key] = value
				}
			}
		}

		// Create dev server
		devServer := theme.NewDevServer(t.Path)
		devServer.NoBrowser = themeDevNoBrowser
		devServer.SensorOptions = sensorOptions
		if themeDevInterval > 0 {
			devServer.Interval = themeDevInterval
		}

		// Setup signal handling
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

		go func() {
			<-sigChan
			fmt.Println("\nShutting down...")
			cancel()
		}()

		// Start the dev server
		if err := devServer.Start(ctx); err != nil {
			return err
		}
		defer devServer.Stop()

		// Wait for shutdown
		devServer.Wait()
		return nil
	},
}

var themeBuildCmd = &cobra.Command{
	Use:   "build [name]",
	Short: "Build a web theme for production",
	Long: `Build a web theme for production use.

This runs the theme's build script (usually via Vite) to produce
optimized static files in the dist/ directory.

If no name is provided, builds the currently selected theme.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var themeName string
		if len(args) > 0 {
			themeName = args[0]
		} else {
			themeName, _ = config.GetTheme()
		}

		if themeName == "" {
			return fmt.Errorf("no theme specified and no theme selected in config\nUse: sensorpanel theme build <name>")
		}

		// Load theme to get path
		t, err := theme.Load(themeName)
		if err != nil {
			if err == theme.ErrThemeNotFound {
				return fmt.Errorf("theme '%s' not found (use 'theme list' to see available themes)", themeName)
			}
			return fmt.Errorf("failed to load theme '%s': %w", themeName, err)
		}

		fmt.Printf("Building theme: %s\n", themeName)
		fmt.Printf("Theme path: %s\n\n", t.Path)

		if err := theme.Build(t.Path); err != nil {
			return err
		}

		fmt.Printf("\nTheme '%s' built successfully!\n", themeName)
		fmt.Printf("Output: %s/dist/\n", t.Path)
		return nil
	},
}

var themeBrowserCmd = &cobra.Command{
	Use:   "browser",
	Short: "Manage headless browser for web theme rendering",
}

var themeBrowserInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Download headless Chrome for web theme rendering",
	Long: `Download Chrome for Testing to render web themes.

This downloads a portable Chrome binary to ~/.cache/sensorpanel/browser/
The browser renders web themes (dist/) to images for the display. Native
themes (native.theme.json, --renderer native) do not need it.

If you have Chrome/Chromium already installed, this is optional.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if browser.IsInstalled() {
			path, _ := browser.BrowserPath()
			fmt.Printf("Chrome already installed at: %s\n", path)
			fmt.Println("Use 'theme browser remove' to remove it first.")
			return nil
		}

		fmt.Printf("Downloading Chrome for Testing v%s...\n", browser.Version())
		fmt.Println("This may take a few minutes.")

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		lastPercent := -1
		err := browser.Download(ctx, func(downloaded, total int64) {
			if total > 0 {
				percent := int(downloaded * 100 / total)
				if percent != lastPercent && percent%10 == 0 {
					fmt.Printf("  %d%% (%d / %d MB)\n", percent, downloaded/1024/1024, total/1024/1024)
					lastPercent = percent
				}
			}
		})
		if err != nil {
			return fmt.Errorf("download failed: %w", err)
		}

		path, _ := browser.BrowserPath()
		fmt.Printf("Chrome installed at: %s\n", path)
		return nil
	},
}

var themeBrowserStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Check headless browser status",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("=== Browser Status ===")

		// Check cached browser
		if path, err := browser.BrowserPath(); err == nil {
			fmt.Printf("Cached:  %s (v%s)\n", path, browser.Version())
		} else {
			fmt.Println("Cached:  Not installed")
		}

		// Check system browser
		if path, err := browser.SystemChromePath(); err == nil {
			fmt.Printf("System:  %s\n", path)
		} else {
			fmt.Println("System:  Not found")
		}

		// Which will be used
		if path, err := browser.GetChromePath(); err == nil {
			fmt.Printf("\nWill use: %s\n", path)
		} else {
			fmt.Println("\nNo browser available!")
			fmt.Println("Run 'sensorpanel theme browser install' to download one.")
		}

		return nil
	},
}

var themeBrowserRemoveCmd = &cobra.Command{
	Use:   "remove",
	Short: "Remove cached headless browser",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := browser.Remove(); err != nil {
			return err
		}
		fmt.Println("Cached browser removed.")
		return nil
	},
}

var themeSDKCmd = &cobra.Command{
	Use:   "sdk",
	Short: "Manage theme SDK",
}

var themeSDKUpdateCmd = &cobra.Command{
	Use:   "update [name]",
	Short: "Update a web theme's SDK to the latest version",
	Long: `Update the sensorpanel SDK files in a theme to the latest version.

This updates the lib/sensorpanel/ directory with the latest SDK files
from sensorpanel. Use this after upgrading sensorpanel to get bug fixes
and new features in themes.

If no name is provided, updates the currently selected theme.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var themeName string
		if len(args) > 0 {
			themeName = args[0]
		} else {
			themeName, _ = config.GetTheme()
		}

		if themeName == "" {
			return fmt.Errorf("no theme specified and no theme selected in config\nUse: sensorpanel theme sdk update <name>")
		}

		// Verify theme exists
		t, err := theme.Load(themeName)
		if err != nil {
			if err == theme.ErrThemeNotFound {
				return fmt.Errorf("theme '%s' not found (use 'theme list' to see available themes)", themeName)
			}
			return err
		}

		fmt.Printf("Updating SDK for theme: %s\n", themeName)
		fmt.Printf("Theme path: %s\n\n", t.Path)

		if err := theme.UpdateSDK(themeName); err != nil {
			return fmt.Errorf("failed to update SDK: %w", err)
		}

		fmt.Println("SDK updated successfully!")
		fmt.Println()
		fmt.Println("Files updated:")
		fmt.Println("  lib/sensorpanel/index.ts")
		fmt.Println("  lib/sensorpanel/types.ts")
		fmt.Println("  lib/sensorpanel/client.ts")
		fmt.Println("  lib/sensorpanel/hooks.ts")
		fmt.Println()
		fmt.Printf("Run 'sensorpanel theme build %s' to rebuild the theme.\n", themeName)

		return nil
	},
}

func init() {
	rootCmd.AddCommand(themeCmd)

	themeCmd.AddCommand(themeListCmd)
	themeCmd.AddCommand(themeCreateCmd)
	themeCmd.AddCommand(themeSelectCmd)
	themeCmd.AddCommand(themePreviewCmd)
	themeCmd.AddCommand(themeDeleteCmd)
	themeCmd.AddCommand(themePathCmd)
	themeCmd.AddCommand(themeSnapshotNativeCmd)
	themeCmd.AddCommand(themeDevCmd)
	themeCmd.AddCommand(themeBuildCmd)
	themeCmd.AddCommand(themeBrowserCmd)
	themeCmd.AddCommand(themeSDKCmd)

	// Flags for theme dev
	themeDevCmd.Flags().BoolVar(&themeDevNoBrowser, "no-browser", false, "Don't open browser automatically")
	themeDevCmd.Flags().Float64VarP(&themeDevInterval, "interval", "i", 1.0, "Sensor update interval in seconds")
	themeDevCmd.Flags().StringSliceVarP(&themeDevOpts, "opt", "o", nil, "Sensor options in key=value format (e.g., disk.mounts=/,/home)")
	themeSnapshotNativeCmd.Flags().StringVarP(&themeSnapshotNativeOutput, "output", "o", "/tmp/sensorpanel-native-snapshot.png", "PNG output path")
	themeSnapshotNativeCmd.Flags().BoolVar(&themeSnapshotOptions.Idle, "idle", false, "Draw the idle screen")
	themeSnapshotNativeCmd.Flags().StringVar(&themeSnapshotOptions.ExternalFn, "external", "", "External data document to show (see 'external push')")
	themeSnapshotNativeCmd.Flags().StringVar(&themeSnapshotOptions.DataFn, "data", "", "JSON provider data to use instead of the live sensors")
	themeSnapshotNativeCmd.Flags().StringVar(&themeSnapshotTime, "time", "", "Clock of the frame as RFC 3339 (default: now)")
	themeSnapshotNativeCmd.Flags().BoolVar(&themeSnapshotOptions.DemoHistory, "demo-history", false, "Fill chart history with a made-up curve")
	themeSnapshotNativeCmd.Flags().BoolVar(&themeSnapshotOptions.Live, "live", false, "Use the running dashboard's saved chart history and external data")
	themeSnapshotNativeCmd.Flags().StringVar(&themeSnapshotOptions.Clip, "clip", "", "Show a frame of this clip")
	themeSnapshotNativeCmd.Flags().IntVar(&themeSnapshotOptions.ClipStart, "clip-start", 0, "Loop frame the clip starts at (default: its first start)")
	themeSnapshotNativeCmd.Flags().IntVar(&themeSnapshotOptions.ClipFrame, "clip-frame", 0, "Frame of the clip, counted from 0")
	themeSnapshotNativeCmd.Flags().BoolVar(&themeSnapshotOptions.Talking, "talking", false, "Set external.talking and show the talk track")

	themeBrowserCmd.AddCommand(themeBrowserInstallCmd)
	themeBrowserCmd.AddCommand(themeBrowserStatusCmd)
	themeBrowserCmd.AddCommand(themeBrowserRemoveCmd)

	themeSDKCmd.AddCommand(themeSDKUpdateCmd)
}

// openBrowser opens a URL in the default browser.
func openBrowser(url string) error {
	var cmd *exec.Cmd

	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return fmt.Errorf("unsupported platform")
	}

	// Don't wait for browser to close
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}
