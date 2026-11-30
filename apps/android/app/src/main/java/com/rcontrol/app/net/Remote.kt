package com.rcontrol.app.net

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import org.json.JSONObject
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Finding the PC when its public address moved.
 *
 * The PC opens a Cloudflare quick tunnel, whose hostname is random and changes
 * every time it starts. It publishes that address to ntfy.sh — a public pub/sub
 * service that needs no account, which is what keeps setup at zero.
 *
 * Two things make that safe:
 *  - the topic is derived from the pairing token (one-way), so only this phone
 *    and the PC can compute it;
 *  - every announcement is HMAC-signed with the same token, so someone who does
 *    learn the topic still cannot point this phone at a rogue server and
 *    harvest the token.
 *
 * Keep this in step with apps/server/internal/announce.
 */
const val DEFAULT_ANNOUNCE_BASE = "https://ntfy.sh"

private const val TOPIC_PREFIX = "rc-"
private const val TOPIC_SALT = "rcontrol/announce/v1:"
private const val ANNOUNCE_VERSION = 1

/** The ntfy topic for a pairing token. Empty token means "not paired yet". */
fun announceTopic(token: String): String {
    val t = token.trim()
    if (t.isEmpty()) return ""
    val digest = MessageDigest.getInstance("SHA-256").digest((TOPIC_SALT + t).toByteArray())
    val hex = digest.joinToString("") { "%02x".format(it) }
    return TOPIC_PREFIX + hex.take(16)
}

/** HMAC over "id\nurl\nts", truncated like the server does. */
fun signAnnouncement(token: String, id: String, url: String, ts: String): String {
    val mac = Mac.getInstance("HmacSHA256")
    mac.init(SecretKeySpec(token.trim().toByteArray(), "HmacSHA256"))
    val raw = mac.doFinal("$id\n$url\n$ts".toByteArray())
    return raw.joinToString("") { "%02x".format(it) }.take(32)
}

/** One announcement, as published by the PC. */
data class Announcement(
    val version: Int,
    val id: String,
    val url: String,
    val ts: String,
    val sig: String,
) {
    /** True only when this phone's token signed it. */
    fun verify(token: String): Boolean {
        if (version != ANNOUNCE_VERSION || url.isBlank() || id.isBlank() || ts.isBlank()) return false
        val want = signAnnouncement(token, id, url, ts)
        return MessageDigest.isEqual(want.toByteArray(), sig.toByteArray())
    }
}

/**
 * Asks the announce channel for the PC's latest URL.
 *
 * Returns null when there is nothing usable: offline, no announcement, or one
 * that fails the signature check (in which case it is ignored on purpose).
 */
suspend fun resolveRemoteUrl(
    token: String,
    serverId: String,
    announceBase: String = DEFAULT_ANNOUNCE_BASE,
    timeoutMs: Long = 8000,
): String? = withContext(Dispatchers.IO) {
    val topic = announceTopic(token)
    if (topic.isEmpty()) return@withContext null
    val client = OkHttpClient.Builder()
        .connectTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .readTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .callTimeout(timeoutMs, TimeUnit.MILLISECONDS)
        .build()
    // since=all asks for the cached messages, so a phone that was offline for a
    // while still finds the most recent address.
    val url = announceBase.trimEnd('/') + "/" + topic + "/json?poll=1&since=all"
    // A publish that just happened can still read back empty while the service
    // replicates it, so try twice before giving up.
    repeat(2) { attempt ->
        if (attempt > 0) delay(700)
        try {
            client.newCall(Request.Builder().url(url).get().build()).execute().use { resp ->
                if (!resp.isSuccessful) return@use
                val body = resp.body?.string().orEmpty()
                newestAnnouncement(token, serverId, body)?.let { return@withContext it.url }
            }
        } catch (_: Exception) {
            // Offline or the service is down: fall through to the next attempt.
        }
    }
    null
}

/**
 * Picks the newest valid announcement out of an ntfy JSON stream (one JSON
 * object per line). Unverifiable or foreign announcements are dropped.
 */
internal fun newestAnnouncement(token: String, serverId: String, stream: String): Announcement? {
    var best: Announcement? = null
    var bestTime = Long.MIN_VALUE
    for (line in stream.lineSequence()) {
        val text = line.trim()
        if (text.isEmpty()) continue
        val event = try {
            JSONObject(text)
        } catch (_: Exception) {
            continue
        }
        if (event.optString("event") != "message") continue
        val payload = event.optString("message")
        if (payload.isEmpty()) continue
        val a = try {
            val j = JSONObject(payload)
            Announcement(
                version = j.optInt("v", 0),
                id = j.optString("id"),
                url = j.optString("url").trimEnd('/'),
                ts = j.optString("ts"),
                sig = j.optString("sig"),
            )
        } catch (_: Exception) {
            continue
        }
        if (!a.verify(token)) continue
        // A phone is bound to one PC; ignore announcements from another one.
        if (serverId.isNotBlank() && a.id != serverId) continue
        val time = event.optLong("time", 0L)
        if (best == null || time >= bestTime) {
            best = a
            bestTime = time
        }
    }
    return best
}
