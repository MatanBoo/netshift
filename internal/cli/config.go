package cli

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/MatanBoo/netshift/internal/api"
	"github.com/MatanBoo/netshift/internal/config"
)

func cmdConfig(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: netshift config <show|validate|apply|confirm|rollback|status> ...")
		return 2
	}
	switch args[0] {
	case "show":
		return cmdConfigShow(args[1:])
	case "validate":
		return cmdConfigValidate(args[1:])
	case "apply":
		return cmdConfigApply(args[1:])
	case "confirm":
		return cmdConfigConfirm(args[1:])
	case "rollback":
		return cmdConfigRollback(args[1:])
	case "status":
		return cmdConfigStatus(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown config command %q\n", args[0])
		return 2
	}
}

func cmdConfigValidate(args []string) int {
	fs := flag.NewFlagSet("config validate", flag.ContinueOnError)
	cfgFlag := fs.String("config", "", "config file (optional if a path argument is given)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := strings.TrimSpace(*cfgFlag)
	if fs.NArg() > 0 {
		path = fs.Arg(0)
	}
	if path == "" {
		path = config.DefaultPath
	}
	if _, err := config.Load(path); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	fmt.Printf("%s is valid\n", path)
	return 0
}

func cmdConfigApply(args []string) int {
	fs := flag.NewFlagSet("config apply", flag.ContinueOnError)
	confirm := fs.Bool("confirm", false, "start a safe apply with automatic rollback")
	timeout := fs.String("timeout", "60s", "rollback window, default 60s")
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	path, flagArgs := splitTargetAndFlags(args)
	if err := fs.Parse(flagArgs); err != nil {
		return 2
	}
	if path == "" && fs.NArg() > 0 {
		path = fs.Arg(0)
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "usage: netshift config apply <path> --confirm [--timeout 60s]")
		return 2
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if _, err := config.LoadBytes(path, data); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.ConfigApplyStatus
	req := api.ConfigApplyRequest{YAML: string(data), Path: path, Confirm: *confirm, Timeout: *timeout}
	if err := apiPOST(sock, "/v1/config/apply", req, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	if *confirm {
		fmt.Printf("safe apply started from %s; confirm within %.0fs or the previous config is restored\n", path, st.RemainingSeconds)
		return 0
	}
	fmt.Printf("config applied from %s\n", path)
	return 0
}

func cmdConfigShow(args []string) int {
	fs := flag.NewFlagSet("config show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var doc api.ConfigDocument
	if err := apiGET(sock, "/v1/config", &doc); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(doc)
	}
	fmt.Print(doc.YAML)
	if doc.YAML != "" && !strings.HasSuffix(doc.YAML, "\n") {
		fmt.Println()
	}
	return 0
}

func cmdConfigConfirm(args []string) int {
	fs := flag.NewFlagSet("config confirm", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.ConfigApplyStatus
	if err := apiPOST(sock, "/v1/config/confirm", map[string]any{}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	fmt.Println("safe apply confirmed")
	return 0
}

func cmdConfigRollback(args []string) int {
	fs := flag.NewFlagSet("config rollback", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.ConfigApplyStatus
	if err := apiPOST(sock, "/v1/config/rollback", map[string]any{}, &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	fmt.Println("safe apply rolled back")
	return 0
}

func cmdConfigStatus(args []string) int {
	fs := flag.NewFlagSet("config status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	socket, cfgPath := clientFlags(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	sock := resolveSocket(*socket, *cfgPath)
	var st api.ConfigApplyStatus
	if err := apiGET(sock, "/v1/config/status", &st); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if *asJSON {
		return printJSON(st)
	}
	if !st.Pending {
		fmt.Println("no safe-apply rollback timer is active")
		return 0
	}
	fmt.Printf("safe-apply rollback timer active: %.0fs remaining\n", st.RemainingSeconds)
	return 0
}
