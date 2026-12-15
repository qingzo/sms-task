package com.smsjob.smstest

import android.app.ActivityManager
import android.app.KeyguardManager
import android.app.NotificationManager
import android.content.Context
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/** 读取锁屏、省电、后台限制等会影响后台发送的状态。 */
object DeviceStatus {

    fun isScreenOn(ctx: Context) = ctx.getSystemService(PowerManager::class.java).isInteractive
    fun isLocked(ctx: Context) = ctx.getSystemService(KeyguardManager::class.java).isKeyguardLocked
    fun isPowerSave(ctx: Context) = ctx.getSystemService(PowerManager::class.java).isPowerSaveMode
    fun isDoze(ctx: Context) = ctx.getSystemService(PowerManager::class.java).isDeviceIdleMode

    fun isIgnoringBatteryOptimizations(ctx: Context) =
        ctx.getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(ctx.packageName)

    fun isBackgroundRestricted(ctx: Context) =
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.P &&
            ctx.getSystemService(ActivityManager::class.java).isBackgroundRestricted

    fun isAirplaneMode(ctx: Context) =
        Settings.Global.getInt(ctx.contentResolver, Settings.Global.AIRPLANE_MODE_ON, 0) == 1

    fun notificationsEnabled(ctx: Context) =
        ctx.getSystemService(NotificationManager::class.java).areNotificationsEnabled()

    /** 发送那一刻的环境，写进发送记录，方便事后判断"锁屏 + 省电"下是否真的发出去了。 */
    fun snapshot(ctx: Context): String = listOf(
        "屏幕" + if (isScreenOn(ctx)) "亮" else "灭",
        if (isLocked(ctx)) "已锁屏" else "未锁屏",
        "省电" + if (isPowerSave(ctx)) "开" else "关",
        "Doze" + if (isDoze(ctx)) "中" else "否",
        "电池白名单" + if (isIgnoringBatteryOptimizations(ctx)) "是" else "否",
    ).joinToString(" | ")

    fun formatTime(ms: Long): String = SimpleDateFormat("MM-dd HH:mm:ss", Locale.CHINA).format(Date(ms))
}
