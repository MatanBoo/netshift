package cli

import (
	"fmt"
	"os"
	"strings"
)

func cmdCompletion(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: netshift completion <bash|zsh|fish>")
		return 2
	}
	script, ok := completionScript(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown shell %q (want bash, zsh, or fish)\n", args[0])
		return 2
	}
	fmt.Print(script)
	return 0
}

func completionScript(shell string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "bash":
		return bashCompletion, true
	case "zsh":
		return zshCompletion, true
	case "fish":
		return fishCompletion, true
	default:
		return "", false
	}
}

const completionCommands = "daemon service status switch auto auto-dhcp cellular-saver usage data-cap test-failover thresholds profile nm network-manager netmgr balance vpn metrics notify web-auth web web-lang interfaces hooks dns conntrack ipv6 rpfilter rp-filter rp_filter recovery doctor speedtest integrations history init validate config support-bundle completion version help"

const bashCompletion = `# bash completion for netshift
_netshift() {
	local cur prev cmd
	COMPREPLY=()
	cur="${COMP_WORDS[COMP_CWORD]}"
	prev="${COMP_WORDS[COMP_CWORD-1]}"
	cmd="${COMP_WORDS[1]}"

	if [[ ${COMP_CWORD} -eq 1 ]]; then
		COMPREPLY=( $(compgen -W "` + completionCommands + `" -- "${cur}") )
		return 0
	fi

	case "${prev}" in
		--config|--socket|--output)
			COMPREPLY=( $(compgen -f -- "${cur}") )
			return 0
			;;
		--action)
			COMPREPLY=( $(compgen -W "alert pause" -- "${cur}") )
			return 0
			;;
		--range)
			COMPREPLY=( $(compgen -W "24h 7d" -- "${cur}") )
			return 0
			;;
		--allow-metered)
			COMPREPLY=( $(compgen -W "on off" -- "${cur}") )
			return 0
			;;
		--scope)
			COMPREPLY=( $(compgen -W "usb all" -- "${cur}") )
			return 0
			;;
		--failover|--failback|--manual|--link-down|--link-up)
			COMPREPLY=( $(compgen -W "on off" -- "${cur}") )
			return 0
			;;
	esac

	case "${cmd}" in
		switch)
			COMPREPLY=( $(compgen -W "primary backup --json --socket --config" -- "${cur}") )
			;;
		auto-dhcp|cellular-saver|data-cap|hooks)
			COMPREPLY=( $(compgen -W "on off --json --socket --config --interval --interfaces --limit --action --override --on-failover --on-failback --on-degraded --test --timeout" -- "${cur}") )
			;;
		usage)
			COMPREPLY=( $(compgen -W "reset --json --socket --config" -- "${cur}") )
			;;
		profile)
			COMPREPLY=( $(compgen -W "set status balanced gaming server --json --socket --config" -- "${cur}") )
			;;
		nm|network-manager|netmgr)
			COMPREPLY=( $(compgen -W "status mode auto enabled disabled --json --socket --config" -- "${cur}") )
			;;
		balance)
			COMPREPLY=( $(compgen -W "status set off auto on --allow-metered --weight --weights --overflow-mbps --overflow-latency-ms --cooldown --json --socket --config" -- "${cur}") )
			;;
		vpn)
			COMPREPLY=( $(compgen -W "status mode auto protect off --json --socket --config" -- "${cur}") )
			;;
		dns|conntrack|ipv6|rpfilter|rp-filter|rp_filter)
			COMPREPLY=( $(compgen -W "status mode auto off flush --json --socket --config" -- "${cur}") )
			;;
		recovery)
			COMPREPLY=( $(compgen -W "status enable disable on off set trigger --after --cooldown --scope --max-attempts --hook --json --socket --config" -- "${cur}") )
			;;
		notify)
			COMPREPLY=( $(compgen -W "list on off test events discord telegram ntfy webhook slack email pushover gotify teams set --json --socket --config --webhook-url --bot-token --chat-id --server-url --topic --token --priority --url --header --host --port --username --password --from --to --api-token --user-key --app-token --clear --failover --failback --manual --link-down --link-up" -- "${cur}") )
			;;
		web-auth)
			COMPREPLY=( $(compgen -W "status set disable --password-stdin --socket --config" -- "${cur}") )
			;;
		web|web-lang)
			COMPREPLY=( $(compgen -W "lang language trust-usb list auto status on off en he ar ru es pt fr de zh --json --socket --config" -- "${cur}") )
			;;
		interfaces)
			COMPREPLY=( $(compgen -W "reorder --json --socket --config" -- "${cur}") )
			;;
		metrics)
			COMPREPLY=( $(compgen -W "--range --json --socket --config" -- "${cur}") )
			;;
		history)
			COMPREPLY=( $(compgen -W "--limit --json --socket --config" -- "${cur}") )
			;;
		thresholds)
			COMPREPLY=( $(compgen -W "--latency --loss --interval --cooldown --recovery --json --socket --config" -- "${cur}") )
			;;
		test-failover)
			COMPREPLY=( $(compgen -W "--duration --json --socket --config" -- "${cur}") )
			;;
		init)
			COMPREPLY=( $(compgen -W "--output" -- "${cur}") )
			COMPREPLY+=( $(compgen -f -- "${cur}") )
			;;
		validate|daemon)
			COMPREPLY=( $(compgen -W "--config" -- "${cur}") )
			COMPREPLY+=( $(compgen -f -- "${cur}") )
			;;
		service)
			COMPREPLY=( $(compgen -W "status start stop restart desktop-defaults" -- "${cur}") )
			return 0
			;;
		config)
			COMPREPLY=( $(compgen -W "show validate apply confirm rollback status --confirm --timeout --json --socket --config" -- "${cur}") )
			COMPREPLY+=( $(compgen -f -- "${cur}") )
			;;
		support-bundle)
			COMPREPLY=( $(compgen -W "-o --output --socket --config" -- "${cur}") )
			COMPREPLY+=( $(compgen -f -- "${cur}") )
			;;
		completion)
			COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") )
			;;
		*)
			COMPREPLY=( $(compgen -W "--json --socket --config" -- "${cur}") )
			;;
	esac
	return 0
}
complete -F _netshift netshift
`

const zshCompletion = `#compdef netshift
# zsh completion for netshift

_netshift() {
	local -a commands
	commands=(
		'daemon:run the monitoring and failover service'
		'service:show or change the systemd unit'
		'status:show active interface, mode, and per-WAN health'
		'switch:force traffic onto one WAN and enter manual mode'
		'auto:return to automatic failover'
		'auto-dhcp:show or toggle built-in backup DHCP'
		'cellular-saver:show or update Cellular Saver'
		'usage:show or reset per-interface usage counters'
		'data-cap:show or update the cellular data cap'
		'test-failover:run the timed backup self-test'
		'thresholds:show or update live failover thresholds'
		'profile:show or apply a failover profile'
		'nm:show or change network-manager coexistence'
		'network-manager:alias for nm'
		'netmgr:alias for nm'
		'balance:show or update local load balancing'
		'vpn:show or change VPN coexistence'
		'metrics:show historical latency and packet-loss buckets'
		'notify:list, mute, configure, or test notifications'
		'web-auth:show, set, or recover Web UI password protection'
		'web:Web UI language and USB trust commands'
		'web-lang:show, list, or set the default Web UI language'
		'interfaces:list WANs or persist a new priority order'
		'hooks:show, edit, or dry-run failover hooks'
		'dns:show, set, or flush DNS failover compatibility'
		'conntrack:show, set, or flush targeted NAT conntrack cleanup'
		'ipv6:show or set IPv6 dual-WAN failover'
		'rpfilter:show or set automatic reverse-path filtering'
		'recovery:show, toggle, tune, or run USB / modem auto-recovery'
		'doctor:run read-only diagnostics'
		'speedtest:run or show a per-interface speedtest'
		'integrations:print Prometheus and Home Assistant endpoints'
		'history:show recent failover events'
		'init:write a commented starter config'
		'validate:strictly validate a config file'
		'config:validate, safely apply, confirm, or roll back configuration'
		'support-bundle:write a redacted diagnostic support archive'
		'completion:print a shell completion script'
		'version:print version and build info'
		'help:show command usage'
	)

	_arguments -C \
		'1:command:->command' \
		'*::arg:->args'

	case $state in
		command)
			_describe -t commands 'netshift command' commands
			;;
		args)
			case $words[1] in
				switch)
					_arguments '1:target:(primary backup)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				auto-dhcp|cellular-saver|data-cap|hooks)
					_arguments '1:mode:(on off reset)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files' '--interval[standby probe interval]:interval:' '--interfaces[comma-separated interfaces]:interfaces:' '--limit[data cap]:limit:' '--action[cap action]:action:(alert pause)' '--override' '--on-failover[command]:command:' '--on-failback[command]:command:' '--on-degraded[command]:command:' '--test[hook event]:event:(failover failback degraded)' '--timeout[hook timeout]:timeout:'
					;;
				usage)
					_arguments '1:action:(reset)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				profile)
					_arguments '1:action:(set status balanced gaming server)' '2:profile:(balanced gaming server)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				nm|network-manager|netmgr)
					_arguments '1:action:(status mode auto enabled disabled)' '2:mode:(auto enabled disabled)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				balance)
					_arguments '1:action:(status set off auto on)' '2:mode:(off auto on)' '--allow-metered[allow metered links]:mode:(on off)' '--weight[interface weight]:weight:' '--weights[comma-separated weights]:weights:' '--overflow-mbps[overflow throughput]:mbps:' '--overflow-latency-ms[overflow latency]:ms:' '--cooldown[cooldown seconds]:seconds:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				vpn)
					_arguments '1:action:(status mode auto protect off)' '2:mode:(auto protect off)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				dns|conntrack)
					_arguments '1:action:(status mode auto off flush)' '2:mode:(auto off)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				ipv6|rpfilter|rp-filter|rp_filter)
					_arguments '1:action:(status mode auto off)' '2:mode:(auto off)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				recovery)
					_arguments '1:action:(status enable disable on off set trigger)' '2:interface:' '--after[stall threshold]:duration:' '--cooldown[recovery cooldown]:duration:' '--scope[recovery scope]:scope:(usb all)' '--max-attempts[max consecutive attempts]:count:' '--hook[recovery hook command]:command:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				notify)
					_arguments '1:target:(list on off test events discord telegram ntfy webhook slack email pushover gotify teams)' '2:action:(on off set test)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files' '--webhook-url[webhook URL]:url:' '--bot-token[Telegram bot token]:token:' '--chat-id[Telegram chat ID]:id:' '--server-url[server URL]:url:' '--topic[ntfy topic]:topic:' '--token[access token]:token:' '--priority[priority]:priority:' '--url[webhook URL]:url:' '--header[webhook header]:header:' '--host[SMTP host]:host:' '--port[SMTP port]:port:' '--username[SMTP username]:user:' '--password[SMTP password]:password:' '--from[SMTP from]:addr:' '--to[SMTP recipients]:addr:' '--api-token[Pushover API token]:token:' '--user-key[Pushover user key]:key:' '--app-token[Gotify application token]:token:' '--clear' '--failover[failover events]:mode:(on off)' '--failback[failback events]:mode:(on off)' '--manual[manual-switch events]:mode:(on off)' '--link-down[link-down events]:mode:(on off)' '--link-up[link-up events]:mode:(on off)'
					;;
				web-auth)
					_arguments '1:action:(status set disable)' '--password-stdin' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				web|web-lang)
					_arguments '1:action:(lang language trust-usb list auto status on off en he ar ru es pt fr de zh)' '2:language:(list auto status on off en he ar ru es pt fr de zh)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				interfaces)
					_arguments '1:action:(reorder)' '2:interfaces:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				metrics)
					_arguments '--range[history range]:range:(24h 7d)' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				history)
					_arguments '--limit[maximum events]:count:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				thresholds)
					_arguments '--latency[latency threshold]:latency:' '--loss[packet loss percent]:percent:' '--interval[probe interval]:interval:' '--cooldown[failover cooldown]:cooldown:' '--recovery[recovery window]:window:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				test-failover)
					_arguments '--duration[test duration]:duration:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				init)
					_arguments '--output[output path]:file:_files'
					;;
				validate|daemon)
					_arguments '--config[config file]:file:_files'
					;;
				service)
					_arguments '1:action:(status start stop restart desktop-defaults)'
					;;
				config)
					_arguments '1:action:(show validate apply confirm rollback status)' '2:path:_files' '--confirm' '--timeout[rollback window]:timeout:' '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				support-bundle)
					_arguments '-o[output archive]:file:_files' '--output[output archive]:file:_files' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
				completion)
					_arguments '1:shell:(bash zsh fish)'
					;;
				*)
					_arguments '--json' '--socket[daemon Unix socket]:path:_files' '--config[config file]:file:_files'
					;;
			esac
			;;
	esac
}

_netshift "$@"
`

const fishCompletion = `# fish completion for netshift
complete -c netshift -f
complete -c netshift -n '__fish_use_subcommand' -a daemon -d 'Run the monitoring and failover service'
complete -c netshift -n '__fish_use_subcommand' -a service -d 'Show or change the systemd unit'
complete -c netshift -n '__fish_use_subcommand' -a status -d 'Show active interface, mode, and per-WAN health'
complete -c netshift -n '__fish_use_subcommand' -a switch -d 'Force traffic onto one WAN'
complete -c netshift -n '__fish_use_subcommand' -a auto -d 'Return to automatic failover'
complete -c netshift -n '__fish_use_subcommand' -a auto-dhcp -d 'Show or toggle built-in backup DHCP'
complete -c netshift -n '__fish_use_subcommand' -a cellular-saver -d 'Show or update Cellular Saver'
complete -c netshift -n '__fish_use_subcommand' -a usage -d 'Show or reset usage counters'
complete -c netshift -n '__fish_use_subcommand' -a data-cap -d 'Show or update the cellular data cap'
complete -c netshift -n '__fish_use_subcommand' -a test-failover -d 'Run the timed backup self-test'
complete -c netshift -n '__fish_use_subcommand' -a thresholds -d 'Show or update live failover thresholds'
complete -c netshift -n '__fish_use_subcommand' -a profile -d 'Show or apply a failover profile'
complete -c netshift -n '__fish_use_subcommand' -a nm -d 'Show or change network-manager coexistence'
complete -c netshift -n '__fish_use_subcommand' -a network-manager -d 'Alias for nm'
complete -c netshift -n '__fish_use_subcommand' -a netmgr -d 'Alias for nm'
complete -c netshift -n '__fish_use_subcommand' -a balance -d 'Show or update local load balancing'
complete -c netshift -n '__fish_use_subcommand' -a vpn -d 'Show or change VPN coexistence'
complete -c netshift -n '__fish_use_subcommand' -a metrics -d 'Show historical latency and packet-loss buckets'
complete -c netshift -n '__fish_use_subcommand' -a notify -d 'List, mute, configure, or test notifications'
complete -c netshift -n '__fish_use_subcommand' -a web-auth -d 'Show, set, or recover Web UI password protection'
complete -c netshift -n '__fish_use_subcommand' -a web -d 'Web UI language and USB trust commands'
complete -c netshift -n '__fish_use_subcommand' -a web-lang -d 'Show, list, or set the default Web UI language'
complete -c netshift -n '__fish_use_subcommand' -a interfaces -d 'List WANs or persist a new priority order'
complete -c netshift -n '__fish_use_subcommand' -a hooks -d 'Show, edit, or dry-run failover hooks'
complete -c netshift -n '__fish_use_subcommand' -a dns -d 'Show, set, or flush DNS failover compatibility'
complete -c netshift -n '__fish_use_subcommand' -a conntrack -d 'Show, set, or flush targeted NAT conntrack cleanup'
complete -c netshift -n '__fish_use_subcommand' -a ipv6 -d 'Show or set IPv6 dual-WAN failover'
complete -c netshift -n '__fish_use_subcommand' -a rpfilter -d 'Show or set automatic reverse-path filtering'
complete -c netshift -n '__fish_use_subcommand' -a recovery -d 'Show, toggle, tune, or run USB / modem auto-recovery'
complete -c netshift -n '__fish_use_subcommand' -a doctor -d 'Run read-only diagnostics'
complete -c netshift -n '__fish_use_subcommand' -a speedtest -d 'Run or show a per-interface speedtest'
complete -c netshift -n '__fish_use_subcommand' -a integrations -d 'Print Prometheus and Home Assistant endpoints'
complete -c netshift -n '__fish_use_subcommand' -a history -d 'Show recent failover events'
complete -c netshift -n '__fish_use_subcommand' -a init -d 'Write a commented starter config'
complete -c netshift -n '__fish_use_subcommand' -a validate -d 'Strictly validate a config file'
complete -c netshift -n '__fish_use_subcommand' -a config -d 'Validate, safely apply, confirm, or roll back configuration'
complete -c netshift -n '__fish_use_subcommand' -a support-bundle -d 'Write a redacted diagnostic support archive'
complete -c netshift -n '__fish_use_subcommand' -a completion -d 'Print a shell completion script'
complete -c netshift -n '__fish_use_subcommand' -a version -d 'Print version and build info'
complete -c netshift -n '__fish_use_subcommand' -a help -d 'Show command usage'

complete -c netshift -n '__fish_seen_subcommand_from status auto auto-dhcp cellular-saver usage data-cap test-failover thresholds profile nm network-manager netmgr balance vpn metrics notify web web-lang interfaces hooks dns conntrack ipv6 rpfilter recovery doctor speedtest integrations history config' -l json -d 'Print JSON'
complete -c netshift -n '__fish_seen_subcommand_from status switch auto auto-dhcp cellular-saver usage data-cap test-failover thresholds profile nm network-manager netmgr balance vpn metrics notify web-auth web web-lang interfaces hooks dns conntrack ipv6 rpfilter recovery doctor speedtest integrations history validate daemon config support-bundle' -l socket -d 'Daemon Unix socket' -r
complete -c netshift -n '__fish_seen_subcommand_from status switch auto auto-dhcp cellular-saver usage data-cap test-failover thresholds profile nm network-manager netmgr balance vpn metrics notify web-auth web web-lang interfaces hooks dns conntrack ipv6 rpfilter recovery doctor speedtest integrations history validate daemon config support-bundle' -l config -d 'Config file' -r

complete -c netshift -n '__fish_seen_subcommand_from switch' -a 'primary backup'
complete -c netshift -n '__fish_seen_subcommand_from auto-dhcp cellular-saver data-cap hooks' -a 'on off'
complete -c netshift -n '__fish_seen_subcommand_from usage' -a reset
complete -c netshift -n '__fish_seen_subcommand_from profile' -a 'set status balanced gaming server'
complete -c netshift -n '__fish_seen_subcommand_from nm network-manager netmgr' -a 'status mode auto enabled disabled'
complete -c netshift -n '__fish_seen_subcommand_from balance' -a 'status set off auto on'
complete -c netshift -n '__fish_seen_subcommand_from vpn' -a 'status mode auto protect off'
complete -c netshift -n '__fish_seen_subcommand_from dns conntrack' -a 'status mode auto off flush'
complete -c netshift -n '__fish_seen_subcommand_from ipv6 rpfilter' -a 'status mode auto off'
complete -c netshift -n '__fish_seen_subcommand_from recovery' -a 'status enable disable on off set trigger'
complete -c netshift -n '__fish_seen_subcommand_from notify' -a 'list on off test events discord telegram ntfy webhook slack email pushover gotify teams set'
complete -c netshift -n '__fish_seen_subcommand_from web-auth' -a 'status set disable'
complete -c netshift -n '__fish_seen_subcommand_from web' -a 'lang language trust-usb'
complete -c netshift -n '__fish_seen_subcommand_from web' -a 'on off status'
complete -c netshift -n '__fish_seen_subcommand_from web-lang' -a 'list auto status en he ar ru es pt fr de zh'
complete -c netshift -n '__fish_seen_subcommand_from interfaces' -a reorder
complete -c netshift -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c netshift -n '__fish_seen_subcommand_from config' -a 'show validate apply confirm rollback status'
complete -c netshift -n '__fish_seen_subcommand_from config' -l confirm -d 'Start a safe apply with automatic rollback'
complete -c netshift -n '__fish_seen_subcommand_from config' -l timeout -d 'Rollback window, default 60s' -r
complete -c netshift -n '__fish_seen_subcommand_from support-bundle' -s o -l output -d 'Output .tar.gz path' -r

complete -c netshift -n '__fish_seen_subcommand_from cellular-saver' -l interval -d 'Standby probe interval' -r
complete -c netshift -n '__fish_seen_subcommand_from cellular-saver data-cap' -l interfaces -d 'Comma-separated interfaces' -r
complete -c netshift -n '__fish_seen_subcommand_from data-cap' -l limit -d 'Cap such as 5GB or 500MB' -r
complete -c netshift -n '__fish_seen_subcommand_from data-cap' -l action -d 'alert or pause' -xa 'alert pause'
complete -c netshift -n '__fish_seen_subcommand_from data-cap' -l override -d 'Allow automatic failover after the cap is reached'
complete -c netshift -n '__fish_seen_subcommand_from test-failover' -l duration -d 'Test duration, 1s to 60s' -r
complete -c netshift -n '__fish_seen_subcommand_from thresholds' -l latency -d 'Latency threshold' -r
complete -c netshift -n '__fish_seen_subcommand_from thresholds' -l loss -d 'Packet loss threshold percent' -r
complete -c netshift -n '__fish_seen_subcommand_from thresholds' -l interval -d 'Probe interval' -r
complete -c netshift -n '__fish_seen_subcommand_from thresholds' -l cooldown -d 'Failover cooldown' -r
complete -c netshift -n '__fish_seen_subcommand_from thresholds' -l recovery -d 'Recovery window' -r
complete -c netshift -n '__fish_seen_subcommand_from recovery' -l after -d 'Stall threshold, such as 30s' -r
complete -c netshift -n '__fish_seen_subcommand_from recovery' -l cooldown -d 'Cooldown between recovery attempts' -r
complete -c netshift -n '__fish_seen_subcommand_from recovery' -l scope -d 'usb or all' -xa 'usb all'
complete -c netshift -n '__fish_seen_subcommand_from recovery' -l max-attempts -d 'Max consecutive recovery attempts' -r
complete -c netshift -n '__fish_seen_subcommand_from recovery' -l hook -d 'Optional recovery hook command' -r
complete -c netshift -n '__fish_seen_subcommand_from metrics' -l range -d '24h or 7d' -xa '24h 7d'
complete -c netshift -n '__fish_seen_subcommand_from history' -l limit -d 'Maximum events to show' -r
complete -c netshift -n '__fish_seen_subcommand_from init' -l output -d 'Write starter config to this path' -r
complete -c netshift -n '__fish_seen_subcommand_from hooks' -l on-failover -d 'Command to run on failover' -r
complete -c netshift -n '__fish_seen_subcommand_from hooks' -l on-failback -d 'Command to run on failback' -r
complete -c netshift -n '__fish_seen_subcommand_from hooks' -l on-degraded -d 'Command to run on degraded' -r
complete -c netshift -n '__fish_seen_subcommand_from hooks' -l test -d 'Dry-run a hook event' -r
complete -c netshift -n '__fish_seen_subcommand_from hooks' -l timeout -d 'Hook timeout' -r
complete -c netshift -n '__fish_seen_subcommand_from web-auth' -l password-stdin -d 'Read the new password from stdin'
complete -c netshift -n '__fish_seen_subcommand_from balance' -l allow-metered -d 'on or off' -xa 'on off'
complete -c netshift -n '__fish_seen_subcommand_from balance' -l weight -d 'Interface weight as iface=N' -r
complete -c netshift -n '__fish_seen_subcommand_from balance' -l weights -d 'Comma-separated iface=N weights' -r
complete -c netshift -n '__fish_seen_subcommand_from balance' -l overflow-mbps -d 'Auto overflow throughput threshold' -r
complete -c netshift -n '__fish_seen_subcommand_from balance' -l overflow-latency-ms -d 'Auto overflow latency threshold' -r
complete -c netshift -n '__fish_seen_subcommand_from balance' -l cooldown -d 'Auto overflow cooldown seconds' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l webhook-url -d 'Channel webhook URL' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l bot-token -d 'Telegram bot token' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l chat-id -d 'Telegram chat ID' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l server-url -d 'ntfy or Gotify server URL' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l topic -d 'ntfy topic' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l token -d 'ntfy access token' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l priority -d 'ntfy or Pushover priority' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l url -d 'Generic webhook URL' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l header -d 'Generic webhook header' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l host -d 'SMTP host' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l port -d 'SMTP port' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l username -d 'SMTP username' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l password -d 'SMTP password' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l from -d 'SMTP from address' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l to -d 'SMTP recipient list' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l api-token -d 'Pushover API token' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l user-key -d 'Pushover user key' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l app-token -d 'Gotify application token' -r
complete -c netshift -n '__fish_seen_subcommand_from notify' -l clear -d 'Clear saved secrets for the selected channel'
complete -c netshift -n '__fish_seen_subcommand_from notify' -l failover -d 'Enable or disable failover notifications' -xa 'on off'
complete -c netshift -n '__fish_seen_subcommand_from notify' -l failback -d 'Enable or disable failback notifications' -xa 'on off'
complete -c netshift -n '__fish_seen_subcommand_from notify' -l manual -d 'Enable or disable manual-switch notifications' -xa 'on off'
complete -c netshift -n '__fish_seen_subcommand_from notify' -l link-down -d 'Enable or disable link-down notifications' -xa 'on off'
complete -c netshift -n '__fish_seen_subcommand_from notify' -l link-up -d 'Enable or disable link-up notifications' -xa 'on off'
`
