package com.rcontrol.app.net

import java.net.URI
import java.net.URLDecoder

/**
 * The `rcontrol://pair?...` deep link that the PC renders as a QR code.
 *
 * It carries every address plus a one-time pairing code, so scanning is the
 * whole setup. It never carries the long-lived token: the phone trades the
 * short code for the token over HTTP, which keeps the permanent credential off
 * screenshots and out of QR history.
 *
 * Deliberately built on java.net.URI rather than android.net.Uri: the parsing
 * rules are the ones the PC uses (Go's url.Values), and keeping them plain JVM
 * means they can be unit tested without a device.
 *
 * Keep this in step with apps/server/internal/pairlink.
 */
data class PairLink(
    val version: Int,
    /** Base URL reachable on the same Wi-Fi, e.g. http://192.168.1.20:7945 */
    val lan: String,
    /** Public tunnel base URL, e.g. https://calm-fox.trycloudflare.com */
    val remote: String,
    /** One-time pairing code. */
    val code: String,
    /** PC name, for the label on Home. */
    val name: String,
    /** Stable server id. */
    val id: String,
) {
    /** Where to try pairing: LAN first, it is faster and costs no tunnel traffic. */
    val endpoints: List<String>
        get() = listOf(lan, remote).filter { it.isNotBlank() }.distinct()
}

/** Parse a scanned link. Returns null when it is not a pairing link at all. */
fun parsePairLink(raw: String): PairLink? {
    val text0 = raw.trim()
    if (text0.isEmpty()) return null
    // Bare addresses typed by hand get a scheme, like the PC side does.
    val text = if (text0.contains("://")) text0 else "http://" + text0
    val uri = try {
        URI(text)
    } catch (_: Exception) {
        return null
    }
    val scheme = uri.scheme?.lowercase()

    // Tolerate a plain address, so "pair with this URL" still works.
    if (scheme == "http" || scheme == "https") {
        if (uri.host.isNullOrBlank()) return null
        val base = text.substringBefore('?').substringBefore('#').trimEnd('/')
        return PairLink(1, base, "", "", "", "")
    }
    if (scheme != "rcontrol" || uri.authority?.lowercase() != "pair") return null

    val q = parseQuery(uri.rawQuery)
    val version = q["v"]?.toIntOrNull() ?: 1
    val lan = q["h"].orEmpty().trimEnd('/')
    val remote = q["r"].orEmpty().trimEnd('/')
    if (lan.isEmpty() && remote.isEmpty()) return null
    return PairLink(
        version = version,
        lan = lan,
        remote = remote,
        code = q["c"].orEmpty(),
        name = q["n"].orEmpty(),
        id = q["id"].orEmpty(),
    )
}

/** Split a base URL into the host/port pair the Settings screen stores. */
fun splitBase(base: String): Pair<String, String>? {
    val uri = try {
        URI(base.trim())
    } catch (_: Exception) {
        return null
    }
    val host = uri.host ?: return null
    val port = when {
        uri.port > 0 -> uri.port
        uri.scheme?.lowercase() == "https" -> 443
        else -> 7945
    }
    return host to port.toString()
}

/** Query string -> params, decoding like a browser would ('+' is a space). */
internal fun parseQuery(rawQuery: String?): Map<String, String> {
    if (rawQuery.isNullOrBlank()) return emptyMap()
    val out = HashMap<String, String>()
    for (part in rawQuery.split('&')) {
        if (part.isEmpty()) continue
        val eq = part.indexOf('=')
        val rawKey = if (eq < 0) part else part.substring(0, eq)
        val rawValue = if (eq < 0) "" else part.substring(eq + 1)
        out[decode(rawKey)] = decode(rawValue)
    }
    return out
}

private fun decode(s: String): String = try {
    URLDecoder.decode(s, "UTF-8")
} catch (_: Exception) {
    s
}
