package io.github.matanboo.netshift.logic

object NightSchedule {
    fun inWindow(hour: Int, startHour: Int, endHour: Int): Boolean {
        val h = hour.coerceIn(0, 23)
        val start = startHour.coerceIn(0, 23)
        val end = endHour.coerceIn(0, 23)
        if (start == end) return true
        return if (start < end) h in start until end else h >= start || h < end
    }

    fun shouldDim(
        alwaysDim: Boolean,
        scheduleEnabled: Boolean,
        hour: Int,
        startHour: Int,
        endHour: Int,
        awakeUntilMs: Long,
        nowMs: Long,
        alertActive: Boolean,
    ): Boolean {
        if (alertActive) return false
        if (nowMs < awakeUntilMs) return false
        if (alwaysDim) return true
        return scheduleEnabled && inWindow(hour, startHour, endHour)
    }
}
