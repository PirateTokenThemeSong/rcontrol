package com.rcontrol.app

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import com.rcontrol.app.ui.App
import com.rcontrol.app.ui.PairRequest
import com.rcontrol.app.ui.theme.RControlTheme

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        handleIntent(intent)
        setContent {
            RControlTheme {
                App()
            }
        }
    }

    // The camera app (or any QR reader) hands us rcontrol://pair?… as a VIEW
    // intent; the app is probably already running in the background, so both
    // entry points have to be covered.
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIntent(intent)
    }

    private fun handleIntent(intent: Intent?) {
        val data = intent?.data?.toString() ?: return
        // Anything on our scheme goes to the pairing screen, even if the link
        // is junk: silence would look like the app ignored the scan.
        if (data.startsWith("rcontrol://")) {
            PairRequest.offer(data)
        }
    }
}
