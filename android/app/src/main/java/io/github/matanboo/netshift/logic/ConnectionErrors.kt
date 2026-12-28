package io.github.matanboo.netshift.logic

import io.github.matanboo.netshift.data.ApiException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketTimeoutException
import java.net.UnknownHostException

enum class ConnectProblem {
    AUTH,
    TIMEOUT,
    REFUSED,
    UNREACHABLE,
    DNS,
    EMPTY_URL,
    OTHER,
}

object ConnectionErrors {
    fun classify(error: Throwable): ConnectProblem {
        if (error is ApiException) {
            if (error.code == 401) return ConnectProblem.AUTH
            if (error.code == 0 && error.message.orEmpty().contains("empty")) return ConnectProblem.EMPTY_URL
        }
        var current: Throwable? = error
        while (current != null) {
            when (current) {
                is SocketTimeoutException -> return ConnectProblem.TIMEOUT
                is UnknownHostException -> return ConnectProblem.DNS
                is NoRouteToHostException -> return ConnectProblem.UNREACHABLE
                is ConnectException -> {
                    val msg = current.message.orEmpty().lowercase()
                    return when {
                        "timed out" in msg || "timeout" in msg -> ConnectProblem.TIMEOUT
                        "refused" in msg -> ConnectProblem.REFUSED
                        else -> ConnectProblem.UNREACHABLE
                    }
                }
            }
            val msg = current.message.orEmpty().lowercase()
            if ("timeout" in msg || "timed out" in msg) return ConnectProblem.TIMEOUT
            if ("econnrefused" in msg || "connection refused" in msg) return ConnectProblem.REFUSED
            current = current.cause
        }
        return ConnectProblem.OTHER
    }
}
