package com.rcontrol.app.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The QR link is the whole setup flow, so its parsing has to match the Go side
 * exactly. These cases mirror apps/server/internal/pairlink/pairlink_test.go.
 */
class PairLinkTest {

    @Test
    fun `parses a full pairing link`() {
        val raw = "rcontrol://pair?c=ABCD2345&h=http%3A%2F%2F192.168.1.20%3A7945" +
            "&id=a3f1c9d2&n=DESKTOP-RICKY&r=https%3A%2F%2Fcalm-fox.trycloudflare.com&v=1"
        val link = parsePairLink(raw)
        assertNotNull(link)
        link!!
        assertEquals("http://192.168.1.20:7945", link.lan)
        assertEquals("https://calm-fox.trycloudflare.com", link.remote)
        assertEquals("ABCD2345", link.code)
        assertEquals("DESKTOP-RICKY", link.name)
        assertEquals("a3f1c9d2", link.id)
        assertEquals(1, link.version)
    }

    @Test
    fun `tries the LAN before the tunnel`() {
        val link = parsePairLink("rcontrol://pair?c=CODE&h=http%3A%2F%2F10.0.0.5%3A7945&r=https%3A%2F%2Fx.trycloudflare.com")
        assertNotNull(link)
        assertEquals(listOf("http://10.0.0.5:7945", "https://x.trycloudflare.com"), link!!.endpoints)
    }

    @Test
    fun `a remote-only link is still usable`() {
        val link = parsePairLink("rcontrol://pair?c=CODE&r=https%3A%2F%2Fx.trycloudflare.com")
        assertNotNull(link)
        assertEquals(listOf("https://x.trycloudflare.com"), link!!.endpoints)
    }

    @Test
    fun `a plain address is accepted as a link`() {
        for (raw in listOf("192.168.1.5:7945", "http://192.168.1.5:7945", "https://pc.example.com/")) {
            val link = parsePairLink(raw)
            assertNotNull("should parse $raw", link)
            assertEquals(1, link!!.endpoints.size)
        }
    }

    @Test
    fun `rejects anything that is not a pairing link`() {
        for (raw in listOf("", "   ", "https://", "rcontrol://other?c=1", "rcontrol://pair?v=1")) {
            assertNull("should reject \"$raw\"", parsePairLink(raw))
        }
    }

    @Test
    fun `decodes escaped names the way the PC encodes them`() {
        val link = parsePairLink("rcontrol://pair?c=AB+CD&h=http%3A%2F%2F1.2.3.4%3A7945&n=Riccardo%27s+PC")
        assertNotNull(link)
        assertEquals("Riccardo's PC", link!!.name)
        // Go's url.Values.Encode writes spaces as '+'.
        assertEquals("AB CD", link.code)
    }

    @Test
    fun `splits base urls into host and port`() {
        assertEquals("192.168.1.20" to "7945", splitBase("http://192.168.1.20:7945"))
        assertEquals("abc.trycloudflare.com" to "443", splitBase("https://abc.trycloudflare.com"))
        assertNull(splitBase("not a url"))
    }

    @Test
    fun `maps http to ws and https to wss`() {
        assertEquals("ws://192.168.1.20:7945", wsBase("http://192.168.1.20:7945"))
        assertEquals("wss://abc.trycloudflare.com", wsBase("https://abc.trycloudflare.com/"))
        assertEquals("ws://host:7945", wsBase("host:7945"))
    }

    @Test
    fun `builds a lan base from host and port`() {
        assertEquals("http://1.2.3.4:7945", lanBaseOf("1.2.3.4", 7945))
        assertEquals("https://x.trycloudflare.com", lanBaseOf("https://x.trycloudflare.com/", 7945))
        assertTrue(lanBaseOf(" 1.2.3.4 ", 7945).endsWith(":7945"))
    }
}
