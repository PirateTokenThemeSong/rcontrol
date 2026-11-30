package com.rcontrol.app.net

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.util.concurrent.TimeUnit

/** What /health tells us about a reachable PC. */
data class Health(
    val name: String,
    val id: String,
    /** The PC's current public tunnel URL, when remote access is on. */
    val remote: String,
)

/**
 * One /health probe. Returns the parsed body, or null when the PC is not
 * reachable at that address. Never throws: a miss is a normal outcome here.
 */
suspend fun health(base: String, timeoutMs: Long = 3000): Health? = withContext(Dispatchers.IO) {
    if (base.isBlank()) return@withContext null
    val client = OkHttpClient.Builder()
        .connectTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .readTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .callTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .build()
    try {
        val req = Request.Builder().url(base.trimEnd('/') + "/health").get().build()
        client.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) return@withContext null
            val body = resp.body?.string().orEmpty()
            val json = JSONObject(body)
            if (!json.optBoolean("ok", false)) return@withContext null
            Health(
                name = json.optString("name"),
                id = json.optString("id"),
                remote = json.optString("remote").trimEnd('/'),
            )
        }
    } catch (_: Exception) {
        null
    }
}

/** Which address we ended up using. */
data class Target(
    val base: String,
    /** True when the session runs through the tunnel rather than the LAN. */
    val remote: Boolean,
    /** A fresher tunnel URL learned on the way, to store for next time. */
    val learnedRemote: String = "",
)

/** Ordered discovery steps, so the UI can say what it is doing. */
enum class ConnectStep { LAN, TUNNEL, LOOKUP }

/**
 * Finds a working address for this PC. Order matters:
 *
 *  1. LAN — fastest, and it also hands us the current tunnel URL, so being at
 *     home silently repairs a stale remote address;
 *  2. the tunnel URL we already have;
 *  3. the announce channel, for the case where the URL changed while we were
 *     away (the PC rebooted, cloudflared restarted).
 *
 * Returns null when the PC is unreachable everywhere. Never throws.
 */
suspend fun resolveTarget(
    host: String,
    port: Int,
    remoteUrl: String,
    token: String,
    serverId: String,
    announceBase: String = DEFAULT_ANNOUNCE_BASE,
    onStep: (ConnectStep) -> Unit = {},
): Target? {
    if (host.isNotBlank()) {
        onStep(ConnectStep.LAN)
        val lanBase = lanBaseOf(host, port)
        val info = health(lanBase, 2500)
        if (info != null) {
            val learned = info.remote
            return Target(lanBase, remote = false, learnedRemote = learned)
        }
    }
    if (remoteUrl.isNotBlank()) {
        onStep(ConnectStep.TUNNEL)
        if (health(remoteUrl, 5000) != null) {
            return Target(remoteUrl, remote = true)
        }
    }
    if (token.isNotBlank()) {
        onStep(ConnectStep.LOOKUP)
        val found = resolveRemoteUrl(token, serverId, announceBase)
        if (found != null && health(found, 6000) != null) {
            return Target(found, remote = true)
        }
    }
    return null
}

/** http://host:port, tolerating a host that already carries a scheme. */
fun lanBaseOf(host: String, port: Int): String {
    val h = host.trim()
    if (h.startsWith("http://") || h.startsWith("https://")) {
        return h.trimEnd('/')
    }
    return "http://$h:$port"
}

/** http(s)://base -> ws(s)://base, so LAN and tunnel sessions share one path. */
fun wsBase(base: String): String {
    val b = base.trim().trimEnd('/')
    return when {
        b.startsWith("https://") -> "wss://" + b.removePrefix("https://")
        b.startsWith("http://") -> "ws://" + b.removePrefix("http://")
        else -> "ws://$b"
    }
}
