package com.lluz.dl_installer

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.MethodChannel
import java.io.File

/**
 * Receives PackageInstaller session results. PENDING_USER_ACTION opens the
 * system confirmation; the final status is reported to Dart as
 * installStatus {package, status: pending|success|failure, message}.
 */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(ctx: Context, intent: Intent) {
        if (intent.action != Installer.ACTION) return
        val pkg = intent.getStringExtra("pkg") ?: ""
        val path = intent.getStringExtra("path")
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm: Intent? = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    @Suppress("DEPRECATION") intent.getParcelableExtra(Intent.EXTRA_INTENT)
                }
                if (confirm != null) {
                    confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    ctx.startActivity(confirm)
                }
                report(pkg, "pending", null)
            }
            PackageInstaller.STATUS_SUCCESS -> {
                path?.let { File(it).delete() }
                report(pkg, "success", null)
            }
            else -> {
                val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
                report(pkg, if (status == PackageInstaller.STATUS_FAILURE_ABORTED) "aborted" else "failure", msg)
            }
        }
    }

    companion object {
        // One channel per Flutter engine (UI and WorkManager background).
        val channels: MutableSet<MethodChannel> = java.util.Collections.synchronizedSet(mutableSetOf())

        fun report(pkg: String, status: String, message: String?) {
            Handler(Looper.getMainLooper()).post {
                val args = mapOf("package" to pkg, "status" to status, "message" to message)
                for (ch in channels.toList()) ch.invokeMethod("installStatus", args)
            }
        }
    }
}
