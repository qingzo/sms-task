package com.smsjob.smstest

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/** Starts the agent after the phone boots or the app is updated, so it goes back online by itself. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
            runCatching { AgentService.start(context) }
        }
    }
}
