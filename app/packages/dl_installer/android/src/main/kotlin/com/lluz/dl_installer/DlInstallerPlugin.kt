package com.lluz.dl_installer

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.pm.PackageInfoCompat
import io.flutter.embedding.engine.plugins.FlutterPlugin
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

/**
 * PackageManager/PackageInstaller bridge for the store. A plugin (not code in
 * MainActivity) so the WorkManager background engine gets it too.
 */
class DlInstallerPlugin : FlutterPlugin, MethodChannel.MethodCallHandler {
    private lateinit var channel: MethodChannel
    private lateinit var ctx: Context

    override fun onAttachedToEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        ctx = binding.applicationContext
        channel = MethodChannel(binding.binaryMessenger, "dl_store/installer")
        channel.setMethodCallHandler(this)
        InstallReceiver.channels.add(channel)
    }

    override fun onDetachedFromEngine(binding: FlutterPlugin.FlutterPluginBinding) {
        channel.setMethodCallHandler(null)
        InstallReceiver.channels.remove(channel)
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        try {
            when (call.method) {
                "installedVersions" -> {
                    val out = HashMap<String, Long>()
                    for (p in call.arguments as List<*>) {
                        val name = p as String
                        try {
                            out[name] = PackageInfoCompat.getLongVersionCode(ctx.packageManager.getPackageInfo(name, 0))
                        } catch (_: Exception) {
                            // not installed
                        }
                    }
                    result.success(out)
                }
                "selfVersion" -> {
                    val pi = ctx.packageManager.getPackageInfo(ctx.packageName, 0)
                    val code = if (Build.VERSION.SDK_INT >= 28) pi.longVersionCode else @Suppress("DEPRECATION") pi.versionCode.toLong()
                    result.success("${pi.versionName ?: "?"} ($code)")
                }
                "sdkInt" -> result.success(Build.VERSION.SDK_INT)
                "canInstall" -> result.success(
                    Build.VERSION.SDK_INT < Build.VERSION_CODES.O || ctx.packageManager.canRequestPackageInstalls()
                )
                "openInstallSettings" -> {
                    ctx.startActivity(
                        Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${ctx.packageName}"))
                            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    )
                    result.success(null)
                }
                "install" -> {
                    val path = call.argument<String>("path")!!
                    val pkg = call.argument<String>("package")!!
                    result.success(Installer.install(ctx, path, pkg))
                }
                "launch" -> {
                    val intent = ctx.packageManager.getLaunchIntentForPackage(call.arguments as String)
                    intent?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)?.let { ctx.startActivity(it) }
                    result.success(intent != null)
                }
                else -> result.notImplemented()
            }
        } catch (e: Exception) {
            result.error("installer", e.message, null)
        }
    }
}
