package io.github.matanboo.netshift.data

data class InterfaceStatus(
    val name: String,
    val role: String,
    val state: String,
    val lossPct: Double,
    val avgLatency: String,
    val currentLatency: String,
    val currentLatencyMs: Double,
    val linkUp: Boolean,
    val address: String,
    val gateway: String,
    val rxBytes: Long,
    val txBytes: Long,
    val totalBytes: Long,
    val cellular: Boolean,
    val priority: Int,
    val p95Latency: String = "",
    val hasIp: Boolean = false,
    val hasGateway: Boolean = false,
    val metric: Int = 0,
    val dns: List<String> = emptyList(),
    val manager: String = "",
    val ipv6Address: String = "",
    val ipv6Gateway: String = "",
    val ipv6Default: Boolean = false,
    val ipv6Suppressed: Boolean = false,
)

data class DataCapStatus(
    val enabled: Boolean,
    val reached: Boolean,
    val usedPercent: Double,
    val usedBytes: Long,
    val limitBytes: Long,
    val interfaces: List<String>,
    val limitValue: Double = 0.0,
    val limitUnit: String = "GB",
    val action: String = "alert_only",
    val override: Boolean = false,
)

data class CellularSaverStatus(
    val enabled: Boolean,
    val interfaces: List<String>,
    val intervalSeconds: Int = 30,
)

data class LastSwitch(
    val time: String,
    val from: String,
    val to: String,
    val reason: String,
    val mode: String,
)

data class ThresholdsStatus(
    val latencyThresholdMs: Double = 150.0,
    val packetLossThreshold: Double = 20.0,
    val probeInterval: String = "2s",
    val cooldown: String = "30s",
    val recoveryWindow: String = "60s",
    val profile: String = "",
    val presets: List<ProfilePreset> = emptyList(),
)

data class ProfilePreset(
    val name: String,
    val latencyThresholdMs: Double,
    val packetLossThreshold: Double,
    val probeInterval: String,
    val cooldown: String,
    val recoveryWindow: String,
)

data class ProfileStatus(
    val current: String = "balanced",
    val presets: List<ProfilePreset> = emptyList(),
)

data class LoadBalanceLink(
    val name: String,
    val weight: Int,
)

data class LoadBalanceExclusion(
    val name: String,
    val reason: String,
)

data class LoadBalanceHop(
    val iface: String,
    val gateway: String,
    val weight: Int,
)

data class LoadBalanceStatus(
    val mode: String = "off",
    val allowMetered: Boolean = false,
    val overflowMbps: Double = 40.0,
    val overflowLatencyMs: Double = 80.0,
    val cooldownSec: Int = 30,
    val weights: Map<String, Int> = emptyMap(),
    val splitting: Boolean = false,
    val overflowActive: Boolean = false,
    val overflowReason: String = "",
    val eligible: List<LoadBalanceLink> = emptyList(),
    val excluded: List<LoadBalanceExclusion> = emptyList(),
    val hops: List<LoadBalanceHop> = emptyList(),
    val primaryMbps: Double = 0.0,
    val primaryLatencyMs: Double = 0.0,
)

data class VpnInterface(
    val name: String,
    val kind: String,
    val path: String,
    val up: Boolean,
)

data class VpnStatus(
    val mode: String = "auto",
    val protection: String = "",
    val fullTunnel: Boolean = false,
    val overlayOnly: Boolean = false,
    val splitDefault: Boolean = false,
    val pauseEcmp: Boolean = false,
    val reason: String = "",
    val interfaces: List<VpnInterface> = emptyList(),
)

data class DnsStatus(
    val mode: String = "auto",
    val backend: String = "",
    val activeInterface: String = "",
    val servers: List<String> = emptyList(),
    val healthy: Boolean = true,
    val fallbackActive: Boolean = false,
    val lastError: String = "",
)

data class ConntrackStatus(
    val mode: String = "auto",
    val available: Boolean = false,
    val detectedBridges: List<String> = emptyList(),
    val lastFlushIp: String = "",
    val lastFlushedCount: Int = 0,
    val lastError: String = "",
)

data class Ipv6InterfaceStatus(
    val name: String,
    val address: String,
    val gateway: String,
    val defaultActive: Boolean,
    val suppressed: Boolean,
)

data class Ipv6Status(
    val mode: String = "auto",
    val available: Boolean = false,
    val interfaces: List<Ipv6InterfaceStatus> = emptyList(),
)

data class RpFilterInterface(
    val name: String,
    val value: Int,
    val effective: Int,
    val adjusted: Boolean,
)

data class RpFilterStatus(
    val mode: String = "auto",
    val all: Int = 0,
    val interfaces: List<RpFilterInterface> = emptyList(),
    val healthy: Boolean = true,
    val lastError: String = "",
)

data class RecoveryLinkStatus(
    val name: String,
    val state: String,
    val reason: String,
    val usb: Boolean,
    val consecutiveAttempts: Int,
    val lastStep: String,
    val lastResult: String,
    val paused: Boolean,
)

data class RecoveryEvent(
    val time: String,
    val iface: String,
    val step: String,
    val attempt: Int,
    val result: String,
    val reason: String,
    val manual: Boolean,
)

data class RecoveryStatus(
    val enabled: Boolean = true,
    val after: String = "30s",
    val cooldown: String = "120s",
    val maxAttempts: Int = 5,
    val scope: String = "usb",
    val hookCommand: String = "",
    val links: List<RecoveryLinkStatus> = emptyList(),
    val events: List<RecoveryEvent> = emptyList(),
)

data class NetworkManagerInterface(
    val name: String,
    val manager: String,
)

data class NetworkManagerStatus(
    val detected: Boolean = false,
    val mode: String = "auto",
    val active: Boolean = false,
    val reconciliations: Long = 0,
    val detectedManagers: List<String> = emptyList(),
    val netplanRenderer: String = "",
    val interfaces: List<NetworkManagerInterface> = emptyList(),
)

data class FailoverTestStatus(
    val running: Boolean = false,
    val remainingSeconds: Double = 0.0,
)

data class HooksStatus(
    val enabled: Boolean = false,
    val onFailover: String = "",
    val onFailback: String = "",
    val onDegraded: String = "",
    val timeout: String = "15s",
    val lastEvent: String = "",
    val lastOutput: String = "",
    val lastError: String = "",
)

data class SpeedtestResult(
    val iface: String,
    val downloadMbps: Double,
    val uploadMbps: Double,
    val pingMs: Double,
    val running: Boolean,
    val error: String,
    val warning: String,
)

data class SpeedtestStatus(
    val running: Boolean = false,
    val results: Map<String, SpeedtestResult> = emptyMap(),
)

data class IntegrationsStatus(
    val prometheusEnabled: Boolean = false,
    val prometheusUrl: String = "",
    val homeAssistantUrl: String = "",
    val homeAssistantYaml: String = "",
)

data class ConfigApplyStatus(
    val pending: Boolean = false,
    val remainingSeconds: Double = 0.0,
    val timeoutSeconds: Int = 0,
    val deadline: String = "",
    val configPath: String = "",
)

data class ConfigDocument(
    val path: String = "",
    val yaml: String = "",
)

data class UsageStatus(
    val resetAt: String = "",
)

data class StatusSnapshot(
    val mode: String,
    val active: String,
    val activeRole: String,
    val uptime: String,
    val lastSwitch: LastSwitch?,
    val interfaces: List<InterfaceStatus>,
    val cellularSaver: CellularSaverStatus,
    val dataCap: DataCapStatus,
    val authEnabled: Boolean,
    val autoDhcp: Boolean = true,
    val ecoStandby: Boolean = true,
    val backupInterface: String = "",
    val backupProbeInterval: String = "",
    val webLanguage: String = "",
    val trustUsbTether: Boolean = false,
    val usage: UsageStatus = UsageStatus(),
    val thresholds: ThresholdsStatus = ThresholdsStatus(),
    val profile: ProfileStatus = ProfileStatus(),
    val loadBalance: LoadBalanceStatus = LoadBalanceStatus(),
    val vpn: VpnStatus = VpnStatus(),
    val dns: DnsStatus = DnsStatus(),
    val conntrack: ConntrackStatus = ConntrackStatus(),
    val ipv6: Ipv6Status = Ipv6Status(),
    val rpFilter: RpFilterStatus = RpFilterStatus(),
    val recovery: RecoveryStatus = RecoveryStatus(),
    val networkManager: NetworkManagerStatus = NetworkManagerStatus(),
    val failoverTest: FailoverTestStatus = FailoverTestStatus(),
    val hooks: HooksStatus = HooksStatus(),
    val speedtest: SpeedtestStatus = SpeedtestStatus(),
    val integrations: IntegrationsStatus = IntegrationsStatus(),
    val configApply: ConfigApplyStatus = ConfigApplyStatus(),
    val uptimeSeconds: Double = 0.0,
)

data class HistoryEvent(
    val time: String,
    val from: String,
    val to: String,
    val reason: String,
    val mode: String,
)

data class AuthStatus(
    val required: Boolean,
    val authenticated: Boolean,
    val usbTrusted: Boolean = false,
    val trustUsbTether: Boolean = false,
)

data class LiveSnapshot(
    val status: StatusSnapshot,
    val history: List<HistoryEvent>,
)

data class DoctorCheck(
    val id: String,
    val name: String,
    val status: String,
    val detail: String,
    val hint: String,
)

data class DoctorReport(
    val ok: Boolean,
    val passed: Int,
    val warned: Int,
    val failed: Int,
    val checks: List<DoctorCheck>,
)

data class InterfacePriority(
    val name: String,
    val priority: Int,
    val role: String,
    val state: String,
    val metric: Int,
    val latency: String,
    val lossPct: Double,
    val active: Boolean,
)

data class InterfacesResponse(
    val active: String,
    val mode: String,
    val chain: List<String>,
    val interfaces: List<InterfacePriority>,
)

data class MetricsPoint(
    val time: String,
    val avgLatencyMs: Double,
    val lossPct: Double,
    val samples: Int,
)

data class MetricsSeries(
    val name: String,
    val role: String,
    val points: List<MetricsPoint>,
)

data class MetricsResponse(
    val range: String,
    val interval: String,
    val interfaces: List<MetricsSeries>,
)

data class NotifyEvents(
    val failover: Boolean = true,
    val failback: Boolean = true,
    val manual: Boolean = true,
    val linkDown: Boolean = true,
    val linkUp: Boolean = true,
)

data class ChannelView(
    val name: String,
    val enabled: Boolean,
    val secretSet: Boolean,
    val fields: Map<String, String> = emptyMap(),
)

data class NotificationsView(
    val enabled: Boolean,
    val events: NotifyEvents,
    val channels: List<ChannelView>,
)

data class FeatureSupport(
    val notifications: Boolean = true,
    val hooks: Boolean = true,
    val speedtest: Boolean = true,
    val interfaces: Boolean = true,
    val integrations: Boolean = true,
    val doctor: Boolean = true,
    val recovery: Boolean = true,
    val vpn: Boolean = true,
    val dns: Boolean = true,
    val conntrack: Boolean = true,
    val ipv6: Boolean = true,
    val rpfilter: Boolean = true,
    val balance: Boolean = true,
    val webLang: Boolean = true,
    val trustUsb: Boolean = true,
    val authUpdate: Boolean = true,
    val config: Boolean = true,
    val supportBundle: Boolean = true,
)

enum class HeroTone { GREEN, AMBER, RED }

data class ConnectionConfig(
    val baseUrl: String,
    val password: String,
)
