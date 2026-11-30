package com.rcontrol.app.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController

@Composable
fun App() {
    val nav = rememberNavController()
    // Session details survive navigation; configuration lives in Settings.
    val session = remember { SessionState() }

    // A pairing link that arrived from the camera app or an in-app scan takes
    // over immediately: pairing is one screen, then it drops into the session.
    val scan = rememberQrScanner { raw -> PairRequest.offer(raw) }
    val request = PairRequest.link
    LaunchedEffect(request) {
        if (request != null) {
            nav.navigate("pair") { launchSingleTop = true }
        }
    }

    NavHost(navController = nav, startDestination = "home") {
        composable("home") {
            HomeScreen(
                session = session,
                onConnect = { nav.navigate("control") },
                onWake = { nav.navigate("wake") },
                onSettings = { nav.navigate("settings") },
                onScan = scan
            )
        }
        composable("pair") {
            PairScreen(
                session = session,
                link = PairRequest.link,
                onPaired = {
                    PairRequest.link = null
                    nav.navigate("control") { popUpTo("home") }
                },
                onManual = {
                    PairRequest.link = null
                    nav.navigate("settings") { popUpTo("home") }
                },
                onBack = {
                    PairRequest.link = null
                    nav.popBackStack()
                }
            )
        }
        composable("wake") {
            WakeScreen(
                session = session,
                onOnline = { nav.navigate("control") { popUpTo("home") } },
                onSettings = { nav.navigate("settings") },
                onBack = { nav.popBackStack() }
            )
        }
        composable("control") {
            ControlScreen(
                session = session,
                onDisconnect = { nav.popBackStack("home", false) },
                onSettings = { nav.navigate("settings") }
            )
        }
        composable("settings") {
            SettingsScreen(
                onBack = { nav.popBackStack() },
                onScan = scan
            )
        }
    }
}
