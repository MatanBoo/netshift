package io.github.matanboo.netshift.logic

object SetupLaunch {
    fun shouldOpen(hasServer: Boolean, setupInFlight: Boolean): Boolean {
        return !hasServer && !setupInFlight
    }
}
