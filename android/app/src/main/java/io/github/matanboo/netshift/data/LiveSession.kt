package io.github.matanboo.netshift.data

import android.os.Handler
import android.os.Looper
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

class LiveSession(
    private val supervisor: ConnectionSupervisor,
    private val onUpdate: (LiveSnapshot?, Boolean, String, String) -> Unit,
) {
    private val main = Handler(Looper.getMainLooper())
    private val io = Executors.newSingleThreadExecutor()
    private val sseIo = Executors.newSingleThreadExecutor()
    private val stop = AtomicBoolean(false)
    private val sseStop = AtomicBoolean(false)
    private var history: List<HistoryEvent> = emptyList()
    private var lastHistoryAt = 0L
    @Volatile private var online = false
    @Volatile private var live = "connecting"

    private val poll = object : Runnable {
        override fun run() {
            if (stop.get()) return
            if (live != "sse") refresh()
            main.postDelayed(this, if (online) 2000 else 4000)
        }
    }

    fun start() {
        stop.set(false)
        sseStop.set(false)
        startSse()
        main.removeCallbacks(poll)
        main.post(poll)
    }

    fun stop() {
        stop.set(true)
        sseStop.set(true)
        main.removeCallbacks(poll)
    }

    fun shutdown() {
        stop()
        io.shutdownNow()
        sseIo.shutdownNow()
    }

    fun refreshNow() {
        io.execute { refreshBlocking() }
    }

    private fun startSse() {
        sseIo.execute {
            var backoff = 1000L
            while (!stop.get()) {
                sseStop.set(false)
                try {
                    live = "sse"
                    supervisor.streamOnce(sseStop) { snap ->
                        history = if (snap.history.isNotEmpty()) snap.history else history
                        online = true
                        live = "sse"
                        main.post { onUpdate(LiveSnapshot(snap.status, history), true, "", live) }
                    }
                    backoff = 1000L
                } catch (_: Exception) {
                    live = "poll"
                    main.post { onUpdate(null, online, "", live) }
                }
                if (stop.get()) break
                try {
                    Thread.sleep(backoff)
                } catch (_: InterruptedException) {
                    break
                }
                backoff = (backoff * 2).coerceAtMost(8000L)
            }
        }
    }

    private fun refresh() {
        io.execute { refreshBlocking() }
    }

    private fun refreshBlocking() {
        try {
            val snap = supervisor.fetchStatus()
            val now = System.currentTimeMillis()
            if (now - lastHistoryAt >= 8_000 || history.isEmpty()) {
                lastHistoryAt = now
                history = try {
                    supervisor.fetchHistory(40)
                } catch (_: Exception) {
                    history
                }
            }
            online = true
            if (live != "sse") live = "poll"
            main.post { onUpdate(LiveSnapshot(snap, history), true, "", live) }
        } catch (e: Exception) {
            online = false
            main.post { onUpdate(null, false, e.message ?: "offline", live) }
        }
    }
}
