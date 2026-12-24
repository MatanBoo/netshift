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
)

data class DataCapStatus(
    val enabled: Boolean,
    val reached: Boolean,
    val usedPercent: Double,
    val usedBytes: Long,
    val limitBytes: Long,
    val interfaces: List<String>,
)

data class CellularSaverStatus(
    val enabled: Boolean,
    val interfaces: List<String>,
)

data class LastSwitch(
    val time: String,
    val from: String,
    val to: String,
    val reason: String,
    val mode: String,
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
)

enum class HeroTone { GREEN, AMBER, RED }

data class ConnectionConfig(
    val baseUrl: String,
    val password: String,
)
