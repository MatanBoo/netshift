package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.data.HeroTone
import io.github.matanboo.netshift.data.InterfaceStatus
import io.github.matanboo.netshift.data.StatusSnapshot

object HeroHealth {
    fun tone(online: Boolean, status: StatusSnapshot?): HeroTone {
        if (!online || status == null) return HeroTone.RED
        val ifaces = status.interfaces
        if (ifaces.isEmpty()) return HeroTone.RED
        if (ifaces.all { it.state.equals("down", ignoreCase = true) }) return HeroTone.RED
        val active = activeInterface(status) ?: return HeroTone.RED
        val state = active.state.lowercase()
        if (state == "down" || state == "degraded") return HeroTone.RED
        if (isFailover(status, active)) return HeroTone.AMBER
        return HeroTone.GREEN
    }

    fun activeInterface(status: StatusSnapshot): InterfaceStatus? {
        return status.interfaces.firstOrNull { it.name == status.active }
            ?: status.interfaces.firstOrNull()
    }

    fun isFailover(status: StatusSnapshot, active: InterfaceStatus? = activeInterface(status)): Boolean {
        if (active == null) return false
        val role = status.activeRole.ifBlank { active.role }.lowercase()
        if (role == "backup" || role == "standby") return true
        if (active.cellular) return true
        val primary = status.interfaces.minByOrNull { it.priority }
        return primary != null && active.name != primary.name
    }
}
