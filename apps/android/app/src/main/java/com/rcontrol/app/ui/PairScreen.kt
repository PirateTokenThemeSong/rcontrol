@file:OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)

package com.rcontrol.app.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.ErrorOutline
import androidx.compose.material.icons.filled.Timer
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.rcontrol.app.R
import com.rcontrol.app.net.PairException
import com.rcontrol.app.net.PairLink
import com.rcontrol.app.net.pairWith
import com.rcontrol.app.net.splitBase
import com.rcontrol.app.ui.components.Panel
import com.rcontrol.app.ui.components.PillTone
import com.rcontrol.app.ui.components.StatusPill
import com.rcontrol.app.ui.theme.Coral
import com.rcontrol.app.ui.theme.Mint

/**
 * A pairing request that arrived from outside the app (a scanned QR or a
 * tapped link). Set by MainActivity, consumed by App().
 */
object PairRequest {
    /** The raw scanned/opened link, kept even when it does not parse. */
    var raw by mutableStateOf<String?>(null)
    var link by mutableStateOf<PairLink?>(null)

    /** Record a scanned code or deep link; null clears it. */
    fun offer(text: String?) {
        raw = text
        link = text?.let { com.rcontrol.app.net.parsePairLink(it) }
    }

    fun clear() {
        raw = null
        link = null
    }
}

private sealed interface PairPhase {
    data class Working(val where: String) : PairPhase
    data object Done : PairPhase
    data object Expired : PairPhase
    data class Failed(val message: String) : PairPhase
    data object NoCode : PairPhase
}

/**
 * Pairs with the PC described by a QR, then drops the user straight into the
 * session. Everything it needs is in the link: no typing, no copy-paste.
 */
@Composable
fun PairScreen(
    session: SessionState,
    link: PairLink?,
    onPaired: () -> Unit,
    onManual: () -> Unit,
    onBack: () -> Unit,
) {
    val ctx = LocalContext.current
    var attempt by remember { mutableIntStateOf(0) }
    var phase by remember { mutableStateOf<PairPhase>(PairPhase.Working("")) }

    LaunchedEffect(link, attempt) {
        val l = link
        if (l == null) {
            phase = PairPhase.NoCode
            return@LaunchedEffect
        }
        if (l.code.isBlank()) {
            phase = PairPhase.NoCode
            return@LaunchedEffect
        }
        phase = PairPhase.Working("")
        var lastError = ""
        for (endpoint in l.endpoints) {
            phase = PairPhase.Working(endpoint)
            // The LAN address is often unreachable from mobile data; do not
            // spend the full remote timeout finding that out.
            val isLan = endpoint == l.lan
            try {
                val paired = pairWith(
                    endpoint,
                    code = l.code,
                    timeoutMs = if (isLan) 5_000 else 20_000,
                )
                val address = splitBase(l.lan.ifBlank { endpoint })
                val next = loadSettings(ctx).copy(
                    host = address?.first ?: "",
                    port = address?.second ?: "7945",
                    token = paired.token,
                    pcName = paired.name.ifBlank { l.name },
                    serverId = paired.id.ifBlank { l.id },
                    // The /pair response carries the freshest tunnel URL.
                    remoteUrl = paired.remote.ifBlank { l.remote },
                )
                saveSettings(ctx, next)
                session.base = endpoint
                session.remote = endpoint != l.lan
                session.host = next.host
                session.port = next.port
                session.token = next.token
                session.pcName = next.pcName
                phase = PairPhase.Done
                onPaired()
                return@LaunchedEffect
            } catch (e: PairException) {
                // An expired code is not fixed by trying another address.
                if (e.expired) {
                    phase = PairPhase.Expired
                    return@LaunchedEffect
                }
                lastError = e.message.orEmpty()
            } catch (e: Exception) {
                lastError = e.message.orEmpty()
            }
        }
        phase = PairPhase.Failed(
            lastError.ifBlank { ctx.getString(R.string.pair_unreachable) }
        )
    }

    Scaffold(
        containerColor = MaterialTheme.colorScheme.background,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.pair_title), style = MaterialTheme.typography.titleLarge) },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.cd_back))
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(
                    containerColor = MaterialTheme.colorScheme.background,
                    titleContentColor = MaterialTheme.colorScheme.onBackground,
                    navigationIconContentColor = MaterialTheme.colorScheme.onSurfaceVariant
                )
            )
        }
    ) { pad ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(pad)
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Panel {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    when (val p = phase) {
                        is PairPhase.Working -> CircularProgressIndicator(
                            Modifier.size(22.dp),
                            strokeWidth = 2.dp,
                            color = MaterialTheme.colorScheme.primary
                        )

                        PairPhase.Done -> Icon(Icons.Default.CheckCircle, null, tint = Mint, modifier = Modifier.size(24.dp))
                        PairPhase.Expired -> Icon(Icons.Default.Timer, null, tint = MaterialTheme.colorScheme.secondary, modifier = Modifier.size(24.dp))
                        is PairPhase.Failed -> Icon(Icons.Default.ErrorOutline, null, tint = Coral, modifier = Modifier.size(24.dp))
                        PairPhase.NoCode -> Icon(Icons.Default.ErrorOutline, null, tint = Coral, modifier = Modifier.size(24.dp))
                    }
                    Text(
                        text = when (phase) {
                            is PairPhase.Working -> stringResource(R.string.pair_working)
                            PairPhase.Done -> stringResource(R.string.pair_done)
                            PairPhase.Expired -> stringResource(R.string.pair_expired_title)
                            is PairPhase.Failed -> stringResource(R.string.pair_failed_title)
                            PairPhase.NoCode -> stringResource(R.string.pair_bad_qr_title)
                        },
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.padding(start = 12.dp)
                    )
                }

                val body = when (val p = phase) {
                    is PairPhase.Working -> if (p.where.isBlank()) {
                        stringResource(R.string.pair_working_hint)
                    } else {
                        stringResource(R.string.pair_trying, p.where)
                    }

                    PairPhase.Done -> stringResource(R.string.pair_done_hint)
                    PairPhase.Expired -> stringResource(R.string.pair_expired_hint)
                    is PairPhase.Failed -> p.message
                    PairPhase.NoCode -> stringResource(R.string.pair_bad_qr_hint)
                }
                Text(
                    body,
                    style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 10.dp)
                )

                // Recovery paths, always available so nobody gets stuck.
                when (phase) {
                    is PairPhase.Failed, PairPhase.Expired, PairPhase.NoCode -> {
                        // Retrying only makes sense when we have a code to retry.
                        if (phase !is PairPhase.NoCode) {
                            Button(
                                onClick = { attempt++ },
                                shape = RoundedCornerShape(16.dp),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(50.dp)
                                    .padding(top = 14.dp)
                            ) { Text(stringResource(R.string.action_retry)) }
                        }
                        OutlinedButton(
                            onClick = onManual,
                            shape = RoundedCornerShape(16.dp),
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(50.dp)
                                .padding(top = 10.dp)
                        ) { Text(stringResource(R.string.pair_enter_pin)) }
                    }

                    else -> {}
                }
            }

            if (phase is PairPhase.Working) {
                StatusPill(
                    stringResource(R.string.pill_pairing),
                    PillTone.Idle,
                    modifier = Modifier.padding(top = 16.dp)
                )
            }
            Box(Modifier.height(8.dp))
        }
    }
}
