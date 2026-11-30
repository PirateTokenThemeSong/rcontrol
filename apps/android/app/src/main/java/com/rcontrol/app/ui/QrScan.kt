package com.rcontrol.app.ui

import android.widget.Toast
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalContext
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import com.rcontrol.app.R

/**
 * In-app QR scanning, powered by the Google code scanner: it needs no camera
 * permission and no preview UI of ours, and it is the same scanner the camera
 * app uses. If Play Services is missing the scan simply fails, so the caller
 * gets an explanation and the pairing screen stays usable by PIN.
 */
@Composable
fun rememberQrScanner(onResult: (String) -> Unit): () -> Unit {
    val ctx = LocalContext.current
    return remember(ctx) {
        {
            try {
                GmsBarcodeScanning.getClient(ctx)
                    .startScan()
                    .addOnSuccessListener { barcode ->
                        val raw = barcode.rawValue
                        if (raw.isNullOrBlank()) {
                            Toast.makeText(ctx, R.string.scan_empty, Toast.LENGTH_SHORT).show()
                        } else {
                            onResult(raw)
                        }
                    }
                    .addOnFailureListener {
                        Toast.makeText(ctx, R.string.scan_unavailable, Toast.LENGTH_LONG).show()
                    }
            } catch (_: Throwable) {
                Toast.makeText(ctx, R.string.scan_unavailable, Toast.LENGTH_LONG).show()
            }
        }
    }
}
