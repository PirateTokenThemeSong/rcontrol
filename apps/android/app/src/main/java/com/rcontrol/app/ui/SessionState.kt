package com.rcontrol.app.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.rcontrol.app.net.RControlClient

/**
 * Connection details for the current session (not the saved settings).
 *
 * [base] is the address we actually reached the PC on — either the LAN
 * (http://ip:port) or the public tunnel (https://…). Screens and the client use
 * it directly, so nothing else has to know which path is in play.
 */
class SessionState {
    var base by mutableStateOf("")
    var host by mutableStateOf("")
    var port by mutableStateOf("7945")
    var token by mutableStateOf("")
    var pcName by mutableStateOf("")
    /** True when the session runs through the tunnel. */
    var remote by mutableStateOf(false)
    var client: RControlClient? = null

    val label: String get() = pcName.ifBlank { host }
}
