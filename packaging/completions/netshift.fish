# fish completion for netshift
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
complete -c netshift -n '__fish_use_subcommand' -a web -d 'Web UI language commands'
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
complete -c netshift -n '__fish_seen_subcommand_from web' -a 'lang language'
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
