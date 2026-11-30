@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)

package com.rcontrol.app.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.Cable
import androidx.compose.material.icons.filled.Cast
import androidx.compose.material.icons.filled.Cloud
import androidx.compose.material.icons.filled.PowerSettingsNew
import androidx.compose.material.icons.filled.QrCodeScanner
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.rcontrol.app.R
import com.rcontrol.app.net.ConnectStep
import com.rcontrol.app.net.ServerInfo
import com.rcontrol.app.net.discoverServers
import com.rcontrol.app.net.health
import com.rcontrol.app.net.resolveTarget
import com.rcontrol.app.ui.components.Panel
import com.rcontrol.app.ui.components.PillTone
import com.rcontrol.app.ui.components.SectionTitle
import com.rcontrol.app.ui.components.StatusPill
import kotlinx.coroutines.launch

/** How the saved PC answered the last probe. */
private enum class Reach { Lan, Remote, Offline, Unknown }

/**
 * Home = the only screen with actions on it: pick a PC, connect, wake it, scan
 * a pairing QR. Nothing here is typed by hand — addresses, tokens and wake
 * settings live behind the gear icon.
 */
@Composable
fun HomeScreen(
    session: SessionState,
    onConnect: () -> Unit,
    onWake: () -> Unit,
    onSettings: () -> Unit,
    onScan: () -> Unit,
) {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()

    var settings by remember { mutableStateOf(loadSettings(ctx)) }
    var servers by remember { mutableStateOf<List<ServerInfo>>(emptyList()) }
    var scanning by remember { mutableStateOf(false) }
    var reach by remember { mutableStateOf(Reach.Unknown) }
    var msg by remember { mutableStateOf("") }
    var connecting by remember { mutableStateOf(false) }
    var step by remember { mutableStateOf("") }

    // Cheap reachability check so the card can say where the PC answers from.
    // Full resolution (including the announce channel) happens on Connect.
    LaunchedEffect(settings.host, settings.port, settings.remoteUrl) {
        reach = when {
            settings.host.isBlank() && settings.remoteUrl.isBlank() -> Reach.Unknown
            health(settings.lanBase, 1200) != null -> Reach.Lan
            settings.remoteUrl.isNotBlank() && health(settings.remoteUrl, 2500) != null -> Reach.Remote
            else -> Reach.Offline
        }
    }

    /**
     * Connect to whichever address answers: LAN first, then the tunnel we know,
     * then the announce channel for a URL that changed while we were away.
     */
    fun connect() {
        val s = settings
        if (s.host.isBlank() && s.remoteUrl.isBlank()) {
            onSettings()
            return
        }
        connecting = true
        msg = ""
        scope.launch {
            val target = resolveTarget(
                host = s.host,
                port = s.portInt,
                remoteUrl = s.remoteUrl,
                token = s.token,
                serverId = s.serverId,
            ) { s0 ->
                step = ctx.getString(
                    when (s0) {
                        ConnectStep.LAN -> R.string.connect_step_lan
                        ConnectStep.TUNNEL -> R.string.connect_step_tunnel
                        ConnectStep.LOOKUP -> R.string.connect_step_lookup
                    }
                )
            }
            connecting = false
            step = ""
            if (target == null) {
                msg = ctx.getString(R.string.connect_unreachable)
                reach = Reach.Offline
                return@launch
            }
            // Being on the LAN hands us the current tunnel URL: store it so the
            // next remote connect skips the lookup.
            if (target.learnedRemote.isNotBlank() && target.learnedRemote != s.remoteUrl) {
                settings = s.copy(remoteUrl = target.learnedRemote)
                saveSettings(ctx, settings)
            }
            reach = if (target.remote) Reach.Remote else Reach.Lan
            session.base = target.base
            session.remote = target.remote
            session.host = s.host.trim()
            session.port = s.port
            session.token = s.token.trim()
            session.pcName = s.pcName
            onConnect()
        }
    }

    fun scan() {
        scanning = true
        msg = ""
        scope.launch {
            try {
                servers = discoverServers()
                if (servers.isEmpty()) msg = ctx.getString(R.string.home_scan_empty)
            } catch (e: Exception) {
                msg = e.message ?: ctx.getString(R.string.home_scan_failed)
            } finally {
                scanning = false
            }
        }
    }

    fun adopt(info: ServerInfo) {
        val next = settings.copy(
            host = info.host,
            port = info.port.toString(),
            pcName = info.name,
            serverId = info.id,
            remoteUrl = info.remote.ifBlank { settings.remoteUrl },
        )
        settings = next
        saveSettings(ctx, next)
        reach = Reach.Lan
        connect()
    }

    Scaffold(containerColor = MaterialTheme.colorScheme.background) { pad ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(pad),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 4.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            item {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 12.dp, bottom = 2.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(stringResource(R.string.app_name), style = MaterialTheme.typography.displaySmall)
                        Text(
                            stringResource(R.string.home_tagline),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                    IconButton(onClick = onScan, enabled = !connecting) {
                        Icon(
                            Icons.Default.QrCodeScanner,
                            contentDescription = stringResource(R.string.action_scan_qr),
                            tint = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                    IconButton(onClick = onSettings) {
                        Icon(
                            Icons.Default.Settings,
                            contentDescription = stringResource(R.string.action_settings),
                            tint = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }
                }
            }

            // ---- the target ----
            item {
                Panel {
                    SectionTitle(stringResource(R.string.section_your_pc), trailing = {
                        when (reach) {
                            Reach.Lan -> StatusPill(stringResource(R.string.status_online), PillTone.Good)
                            Reach.Remote -> StatusPill(stringResource(R.string.status_remote), PillTone.Good)
                            Reach.Offline -> StatusPill(stringResource(R.string.status_offline), PillTone.Warn)
                            Reach.Unknown -> if (settings.host.isNotBlank() || settings.paired)
                                StatusPill(stringResource(R.string.status_saved), PillTone.Idle)
                        }
                    })

                    when {
                        settings.host.isBlank() && settings.remoteUrl.isBlank() -> {
                            Text(
                                stringResource(R.string.home_no_pc),
                                style = MaterialTheme.typography.titleLarge,
                                modifier = Modifier.padding(top = 10.dp)
                            )
                            Text(
                                stringResource(R.string.home_no_pc_hint),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 4.dp)
                            )
                        }

                        else -> {
                            Text(
                                settings.label,
                                style = MaterialTheme.typography.titleLarge,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(top = 10.dp)
                            )
                            Text(
                                when {
                                    reach == Reach.Remote -> stringResource(R.string.home_via_remote)
                                    settings.host.isNotBlank() -> "${settings.host}:${settings.port}"
                                    else -> stringResource(R.string.home_via_remote)
                                },
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.padding(top = 2.dp)
                            )
                        }
                    }

                    Row(
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.padding(top = 16.dp)
                    ) {
                        Button(
                            onClick = {
                                if (settings.host.isBlank() && settings.remoteUrl.isBlank()) onSettings()
                                else connect()
                            },
                            enabled = !connecting,
                            shape = RoundedCornerShape(16.dp),
                            modifier = Modifier
                                .weight(1.5f)
                                .height(54.dp)
                        ) {
                            if (connecting) {
                                CircularProgressIndicator(
                                    Modifier.size(18.dp),
                                    color = MaterialTheme.colorScheme.onPrimary,
                                    strokeWidth = 2.dp
                                )
                            } else {
                                Icon(Icons.Default.Cast, contentDescription = null, modifier = Modifier.size(19.dp))
                            }
                            Text(
                                stringResource(
                                    if (settings.host.isBlank() && settings.remoteUrl.isBlank())
                                        R.string.action_set_up_pc else R.string.action_connect
                                ),
                                modifier = Modifier.padding(start = 8.dp)
                            )
                        }
                        OutlinedButton(
                            onClick = onWake,
                            enabled = settings.host.isNotBlank() && !connecting,
                            shape = RoundedCornerShape(16.dp),
                            modifier = Modifier
                                .weight(1f)
                                .height(54.dp)
                        ) {
                            Icon(
                                Icons.Default.PowerSettingsNew,
                                contentDescription = null,
                                modifier = Modifier.size(18.dp)
                            )
                            Text(stringResource(R.string.action_wake), modifier = Modifier.padding(start = 8.dp))
                        }
                    }

                    // Live progress: which address we are trying right now.
                    if (connecting && step.isNotBlank()) {
                        Text(
                            step,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 10.dp)
                        )
                    }
                    if (msg.isNotBlank()) {
                        Text(
                            msg,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.padding(top = 10.dp)
                        )
                    }
                    // Empty state: scanning is the fast way in, so offer it here.
                    if (settings.host.isBlank() && settings.remoteUrl.isBlank()) {
                        OutlinedButton(
                            onClick = onScan,
                            shape = RoundedCornerShape(16.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(48.dp)
                                .padding(top = 12.dp)
                        ) {
                            Icon(Icons.Default.QrCodeScanner, contentDescription = null, modifier = Modifier.size(18.dp))
                            Text(stringResource(R.string.action_scan_qr), modifier = Modifier.padding(start = 8.dp))
                        }
                    }
                }
            }

            // ---- discovered PCs ----
            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    SectionTitle(stringResource(R.string.section_network), trailing = {
                        if (scanning) {
                            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        } else {
                            TextButton(onClick = { scan() }) {
                                Icon(
                                    Icons.Default.Refresh,
                                    contentDescription = null,
                                    modifier = Modifier.size(17.dp)
                                )
                                Text(stringResource(R.string.action_scan), modifier = Modifier.padding(start = 6.dp))
                            }
                        }
                    })

                    if (servers.isEmpty()) {
                        Text(
                            stringResource(
                                if (scanning) R.string.home_scanning else R.string.home_scan_hint
                            ),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant
                        )
                    }

                    servers.forEach { s ->
                        ServerRow(
                            info = s,
                            selected = s.host == settings.host && s.port.toString() == settings.port,
                            onConnect = { adopt(s) }
                        )
                    }

                    if (msg.isNotBlank() && servers.isEmpty()) {
                        Text(
                            msg,
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.padding(top = 2.dp)
                        )
                    }
                }
            }

            item { Spacer(Modifier.height(4.dp)) }
        }
    }
}

@Composable
private fun ServerRow(info: ServerInfo, selected: Boolean, onConnect: () -> Unit) {
    Surface(
        onClick = onConnect,
        shape = RoundedCornerShape(16.dp),
        color = if (selected) MaterialTheme.colorScheme.primaryContainer
        else MaterialTheme.colorScheme.surface,
        border = BorderStroke(
            1.dp,
            if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outline
        ),
        modifier = Modifier.fillMaxWidth()
    ) {
        Row(
            Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Box(
                Modifier
                    .size(36.dp)
                    .background(MaterialTheme.colorScheme.surfaceVariant, RoundedCornerShape(12.dp)),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    if (info.remote.isNotBlank()) Icons.Default.Cloud else Icons.Default.Cable,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(19.dp)
                )
            }
            Column(Modifier.weight(1f)) {
                Text(
                    info.name,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Text(
                    "${info.host}:${info.port}",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
            }
            if (info.auth) StatusPill(stringResource(R.string.pill_auth), PillTone.Good)
            else StatusPill(stringResource(R.string.pill_open), PillTone.Warn)
            Icon(
                Icons.AutoMirrored.Filled.ArrowForward,
                contentDescription = null,
                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(18.dp)
            )
        }
    }
}
