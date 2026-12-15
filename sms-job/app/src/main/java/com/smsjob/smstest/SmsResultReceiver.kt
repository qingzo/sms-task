package com.smsjob.smstest

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.telephony.SmsMessage

/** 接收短信的发送结果（sentIntent）和送达回执（deliveryIntent）。 */
class SmsResultReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        val id = intent.getLongExtra(EXTRA_ID, -1)
        val part = intent.getIntExtra(EXTRA_PART, 0)
        when (intent.action) {
            ACTION_SENT -> {
                val code = resultCode
                RecordStore.update(context, id) { it.sentResults[part] = code }
                TaskResults.check(context, id)
            }
            ACTION_DELIVERED -> {
                val status = runCatching {
                    val pdu = intent.getByteArrayExtra("pdu")
                    val format = intent.getStringExtra("format")
                    SmsMessage.createFromPdu(pdu, format).status
                }.getOrDefault(-1)
                RecordStore.update(context, id) { it.deliveryResults[part] = status }
            }
        }
    }

    companion object {
        const val ACTION_SENT = "com.smsjob.smstest.SENT"
        const val ACTION_DELIVERED = "com.smsjob.smstest.DELIVERED"
        const val EXTRA_ID = "id"
        const val EXTRA_PART = "part"
    }
}
