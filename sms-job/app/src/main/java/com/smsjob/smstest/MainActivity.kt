package com.smsjob.smstest

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.text.InputType
import android.view.Gravity
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.RadioButton
import android.widget.RadioGroup
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.smsjob.smstest.AgentState.Phase
import java.util.Calendar

class MainActivity : Activity() {

    private lateinit var connBox: LinearLayout
    private lateinit var permissionBox: LinearLayout
    private lateinit var simBox: LinearLayout
    private lateinit var limitBox: LinearLayout
    private lateinit var statusBox: LinearLayout
    private lateinit var recordBox: LinearLayout
    private lateinit var simGroup: RadioGroup
    private lateinit var toInput: EditText
    private lateinit var bodyInput: EditText
    private lateinit var scroll: ScrollView
    private lateinit var sendCard: LinearLayout

    private var sims: List<SimInfo> = emptyList()
    private val recordListener: () -> Unit = { renderRecords(); renderConnection() }
    private val stateListener: () -> Unit = { renderConnection() }

    private val requiredPermissions: Array<String>
        get() = buildList {
            add(Manifest.permission.SEND_SMS)
            add(Manifest.permission.READ_PHONE_STATE)
            add(Manifest.permission.READ_PHONE_NUMBERS)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) add(Manifest.permission.POST_NOTIFICATIONS)
        }.toTypedArray()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(16), dp(20), dp(16), dp(32))
        }

        // Long-pressing the title changes the server, for testing against another one.
        root.addView(TextView(this).apply {
            text = "AntCode"
            textSize = 22f
            setTypeface(typeface, Typeface.BOLD)
            setTextColor(Color.parseColor("#111111"))
            setOnLongClickListener { editServer(); true }
        })

        root.addView(sectionTitle("连接状态"))
        connBox = card().also { root.addView(it) }

        root.addView(sectionTitle("权限与 SIM 卡"))
        permissionBox = card().also { root.addView(it) }
        simBox = card().also { root.addView(it) }

        root.addView(sectionTitle("短信系统限制"))
        limitBox = card().also { root.addView(it) }

        root.addView(sectionTitle("后台运行检测"))
        statusBox = card().also { root.addView(it) }

        root.addView(sectionTitle("发送记录"))
        recordBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }.also { root.addView(it) }

        root.addView(sectionTitle("手动测试发送"))
        sendCard = card().also { root.addView(it) }
        sendCard.addView(hint("不经过服务器，直接用选中的卡发一条短信，用来确认这张卡能不能发。"))
        sendCard.addView(label("选择发送卡"))
        simGroup = RadioGroup(this).also { sendCard.addView(it) }
        sendCard.addView(label("收件人号码"))
        toInput = EditText(this).apply {
            inputType = InputType.TYPE_CLASS_PHONE
            hint = "例如 13800138000"
            setText(prefs().getString("to", ""))
        }
        sendCard.addView(toInput)
        sendCard.addView(label("短信内容"))
        bodyInput = EditText(this).apply {
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE
            minLines = 2
        }
        sendCard.addView(bodyInput)
        sendCard.addView(button("立即发送") { sendTest() })

        scroll = ScrollView(this).apply { addView(root) }
        setContentView(scroll)
        resetBody()
        AgentService.start(this)
    }

    override fun onResume() {
        super.onResume()
        RecordStore.addListener(recordListener)
        AgentState.addListener(stateListener)
        refreshAll()
    }

    override fun onPause() {
        super.onPause()
        RecordStore.removeListener(recordListener)
        AgentState.removeListener(stateListener)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        refreshAll()
        // SIM cards can be read now; start over so the server gets them.
        if (AgentState.phase == Phase.ONLINE) AgentService.restart(this)
    }

    private fun refreshAll() {
        renderConnection()
        renderPermissions()
        renderSims()
        renderLimits()
        renderStatus()
        renderRecords()
    }

    // ---------- 连接状态 ----------

    private fun renderConnection() {
        connBox.removeAllViews()
        when (AgentState.phase) {
            Phase.ENROLLING -> {
                val code = AgentState.pairCode
                if (code != null) {
                    connBox.addView(text("等待后台批准接入"))
                    connBox.addView(TextView(this).apply {
                        text = code
                        textSize = 48f
                        letterSpacing = 0.3f
                        gravity = Gravity.CENTER
                        setTypeface(Typeface.MONOSPACE, Typeface.BOLD)
                        setTextColor(Color.parseColor("#111111"))
                        setPadding(0, dp(8), 0, dp(8))
                    })
                    connBox.addView(hint("请管理员在后台「设备 → 待接入」中核对这个配对码，点「接入」。批准后几秒内自动连上，不需要在手机上操作。"))
                } else {
                    connBox.addView(text("⏳ 正在申请接入…"))
                }
            }
            Phase.REJECTED -> {
                connBox.addView(text("❌ 接入申请被拒绝"))
                connBox.addView(hint("如果是误操作，点下面的按钮重新申请，会生成新的配对码。"))
                connBox.addView(button("重新申请") {
                    Config.resetDeviceKey(this)
                    AgentService.restart(this)
                })
            }
            Phase.ONLINE -> {
                connBox.addView(text("✅ 已连接" + Config.deviceName(this).let { if (it.isNotEmpty()) " · $it" else "" }))
                connBox.addView(text(todaySummary()))
            }
            Phase.STARTING, Phase.CONNECTING -> connBox.addView(text("⏳ 正在连接服务器…"))
            Phase.RETRYING -> connBox.addView(text("⚠️ 连接中断，正在自动重连"))
        }
        AgentState.detail.takeIf { it.isNotEmpty() }?.let { connBox.addView(hint(it)) }
        connBox.addView(hint("服务器：${Config.serverUrl(this)}" + if (Config.isDefaultServer(this)) "" else "（已手动修改）"))
        if (AgentState.phase != Phase.ONLINE && AgentState.phase != Phase.REJECTED) {
            connBox.addView(button("立即重试") { AgentService.restart(this) })
        }
    }

    private fun todaySummary(): String {
        val start = Calendar.getInstance().apply {
            set(Calendar.HOUR_OF_DAY, 0); set(Calendar.MINUTE, 0); set(Calendar.SECOND, 0); set(Calendar.MILLISECOND, 0)
        }.timeInMillis
        val today = RecordStore.all(this).filter { it.taskId > 0 && it.time >= start }
        val outcomes = today.map { it.outcome() }
        val ok = outcomes.count { it?.first == true }
        val failed = outcomes.count { it?.first == false }
        return "今日发送 ${today.size} 条：成功 $ok，失败 $failed" + if (today.size > ok + failed) "，发送中 ${today.size - ok - failed}" else ""
    }

    /** Hidden: point the app at another server, e.g. a computer on the same Wi-Fi while testing. */
    private fun editServer() {
        val input = EditText(this).apply {
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            setText(Config.serverUrl(this@MainActivity))
        }
        AlertDialog.Builder(this)
            .setTitle("服务器地址")
            .setMessage("修改后需要重新接入。默认：${BuildConfig.SERVER_URL}")
            .setView(input)
            .setPositiveButton("保存") { _, _ ->
                val url = input.text.toString().trim()
                if (!url.matches(Regex("^https?://[^\\s/]+.*"))) return@setPositiveButton toast("地址要以 http:// 或 https:// 开头")
                Config.setServerUrl(this, url.takeIf { it.trimEnd('/') != BuildConfig.SERVER_URL })
                AgentService.restart(this)
                refreshAll()
            }
            .setNeutralButton("恢复默认") { _, _ ->
                Config.setServerUrl(this, null)
                AgentService.restart(this)
                refreshAll()
            }
            .setNegativeButton("取消", null)
            .show()
    }

    // ---------- 权限与 SIM ----------

    private fun renderPermissions() {
        permissionBox.removeAllViews()
        val names = mapOf(
            Manifest.permission.SEND_SMS to "发送短信",
            Manifest.permission.READ_PHONE_STATE to "电话（读取 SIM 状态）",
            Manifest.permission.READ_PHONE_NUMBERS to "读取本机号码",
            "android.permission.POST_NOTIFICATIONS" to "通知（显示运行状态）",
        )
        val missing = requiredPermissions.filter { checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        requiredPermissions.forEach {
            permissionBox.addView(text((if (it in missing) "❌ " else "✅ ") + names[it]))
        }
        if (missing.isNotEmpty()) {
            permissionBox.addView(button("申请权限") { requestPermissions(missing.toTypedArray(), 1) })
            permissionBox.addView(button("被拒绝了？去应用设置里手动开启") { openAppDetails() })
        }
        permissionBox.addView(hint("ColorOS 等系统的「发送短信」权限可能是「每次询问」，会弹框挡住自动发送。请在 设置 → 应用 → AntCode → 权限 → 短信 中改为「始终允许」。"))
    }

    private fun renderSims() {
        simBox.removeAllViews()
        val report = SimReader.read(this)
        sims = report.sims
        simBox.addView(button("重新读取 SIM 卡") { renderSims() })
        report.error?.let { simBox.addView(text("⚠️ $it")) }
        if (report.error == null && sims.isEmpty()) simBox.addView(text("⚠️ 没有读取到可用的 SIM 卡，这台手机接不到任务"))
        sims.forEach { s ->
            simBox.addView(text(
                (if (s.inService == false) "⚠️" else "📶") + " 卡${s.slot + 1}：${s.carrier}\n" +
                    "   号码：${s.number ?: "未读取到（可以在后台手动填写）"}\n" +
                    "   网络：${s.network}   信号：${s.signal}\n" +
                    "   服务：${s.service}",
            ))
            if (s.inService == false) {
                simBox.addView(hint("卡${s.slot + 1} 没有注册到任何网络，后台不会给它派任务。境外卡请在 设置 → 移动网络 中打开漫游或手动选择网络；仍然不行，说明这张卡在当地用不了。"))
            }
        }
        report.emptySlots.forEach { simBox.addView(text("▫️ $it")) }

        // 同步刷新手动发送的卡选项，尽量保留原来的选择
        val previous = simGroup.checkedRadioButtonId
        simGroup.removeAllViews()
        sims.forEach { s ->
            simGroup.addView(RadioButton(this).apply {
                id = s.subId
                text = s.label
            })
        }
        when {
            sims.any { it.subId == previous } -> simGroup.check(previous)
            sims.isNotEmpty() -> simGroup.check(sims.first().subId)
        }
    }

    // ---------- 短信系统限制 ----------

    private fun renderLimits() {
        limitBox.removeAllViews()
        limitBox.addView(hint("Android 自带两道检查，触发时会弹窗等人确认，没人点，自动发送就会卡住：① 同一个 APP 30 分钟内发超过 30 条；② 每条发往 96831 这类短号码的短信。"))
        when (SmsLimits.apply(this)) {
            SmsLimits.State.LIFTED -> limitBox.addView(text("✅ 已解除：发送频率上限、短号码确认"))
            SmsLimits.State.NEEDS_REBOOT -> {
                limitBox.addView(text("⚠️ 短号码确认已解除；发送频率上限要重启手机一次才生效"))
                limitBox.addView(hint("方便时重启一次手机即可，重启后 APP 会自动启动。"))
            }
            SmsLimits.State.FAILED -> {
                limitBox.addView(text("❌ 已授权，但系统拒绝修改设置"))
                shortCodeGuide()
            }
            SmsLimits.State.NO_PERMISSION -> {
                limitBox.addView(text("⚠️ 未解除，需要用电脑授权一次"))
                limitBox.addView(hint("在开发者选项里打开「USB 调试」，用数据线连上装有 adb 的电脑，执行下面这条命令。然后回到这里点「重新检测」，再重启一次手机。之后一直有效，可以关掉 USB 调试。"))
                limitBox.addView(text(SmsLimits.GRANT_COMMAND).apply {
                    typeface = Typeface.MONOSPACE
                    textSize = 12f
                    setTextIsSelectable(true)
                })
                limitBox.addView(button("复制命令") { copy(SmsLimits.GRANT_COMMAND) })
                shortCodeGuide()
            }
        }
        limitBox.addView(button("重新检测") { renderLimits() })
    }

    /** Without the adb grant, short codes can still be allowed once by hand through the system's own dialog. */
    private fun shortCodeGuide() {
        limitBox.addView(hint(
            "暂时没有电脑时，至少先放行短号码：点「授权短号码」，再到下方「手动测试发送」点「立即发送」，" +
                "系统弹窗里勾选「记住我的选择」后点「发送」。这条短信会真实发出。" +
                "之后 AntCode 才会出现在 设置 → 应用 → 特殊应用权限 → 付费短信 里，确认是「始终允许」。" +
                "发送频率上限没有手动放行的办法，只能用电脑授权。",
        ))
        val row = LinearLayout(this)
        row.addView(button("授权短号码") { prepareShortCodeSend() })
        row.addView(button("付费短信设置") { openPremiumSms() })
        limitBox.addView(row)
    }

    private fun prepareShortCodeSend() {
        toInput.setText(SHORT_CODE)
        scroll.post { scroll.smoothScrollTo(0, sendCard.top) }
        toast("已填好 $SHORT_CODE，点「立即发送」，弹窗里勾选「记住我的选择」")
    }

    private fun openPremiumSms() {
        val premium = Intent().setComponent(ComponentName("com.android.settings", "com.android.settings.Settings\$PremiumSmsAccessActivity"))
        if (runCatching { startActivity(premium) }.isSuccess) return
        toast("请在 设置 → 应用 → 特殊应用权限 → 付费短信 中设置")
        open(Intent(Settings.ACTION_SETTINGS))
    }

    private fun copy(s: String) {
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("adb", s))
        toast("已复制")
    }

    // ---------- 后台运行检测 ----------

    private fun renderStatus() {
        statusBox.removeAllViews()
        statusBox.addView(hint("手机要一直在后台接任务，以下几项都需要打开，否则锁屏后可能被系统停掉。手机最好一直插着充电。"))
        statusRow(!DeviceStatus.isAirplaneMode(this), "飞行模式：" + if (DeviceStatus.isAirplaneMode(this)) "已开启（无法发短信）" else "关闭")
        statusRow(!DeviceStatus.isPowerSave(this), "系统省电模式：" + if (DeviceStatus.isPowerSave(this)) "已开启（建议关闭）" else "关闭",
            "省电设置") { open(Intent(Settings.ACTION_BATTERY_SAVER_SETTINGS)) }
        statusRow(DeviceStatus.isIgnoringBatteryOptimizations(this),
            "电池优化白名单：" + if (DeviceStatus.isIgnoringBatteryOptimizations(this)) "已加入" else "未加入（后台可能被限制）",
            "加入白名单") { requestIgnoreBatteryOptimizations() }
        statusRow(!DeviceStatus.isBackgroundRestricted(this),
            "后台运行限制：" + if (DeviceStatus.isBackgroundRestricted(this)) "已被限制" else "未限制",
            "应用设置") { openAppDetails() }
        statusRow(DeviceStatus.notificationsEnabled(this),
            "通知：" + if (DeviceStatus.notificationsEnabled(this)) "已允许" else "未允许（看不到运行状态）",
            "通知设置") { openNotificationSettings() }

        statusBox.addView(hint("以下 ColorOS 开关没有公开接口可以检测，请手动确认已打开："))
        statusRow(null, "自启动 / 允许后台行为", "去设置") { openColorOsStartup() }
        statusRow(null, "耗电管理：允许后台行为、允许完全后台行为", "应用设置") { openAppDetails() }
        statusBox.addView(button("重新检测") { renderStatus() })
    }

    private fun statusRow(ok: Boolean?, msg: String, actionLabel: String? = null, action: (() -> Unit)? = null) {
        val icon = when (ok) { true -> "✅ "; false -> "⚠️ "; null -> "• " }
        val row = LinearLayout(this).apply { gravity = Gravity.CENTER_VERTICAL }
        row.addView(text(icon + msg), LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        if (actionLabel != null && action != null) row.addView(button(actionLabel, action))
        statusBox.addView(row)
    }

    @SuppressLint("BatteryLife")
    private fun requestIgnoreBatteryOptimizations() {
        open(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))
    }

    private fun openNotificationSettings() {
        open(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))
    }

    private fun openAppDetails() {
        open(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
    }

    /** ColorOS 不同版本的自启动管理页面路径不同，依次尝试，都不行就打开应用详情。 */
    private fun openColorOsStartup() {
        val candidates = listOf(
            ComponentName("com.oplus.safecenter", "com.oplus.safecenter.startupapp.view.StartupAppListActivity"),
            ComponentName("com.coloros.safecenter", "com.coloros.safecenter.startupapp.StartupAppListActivity"),
            ComponentName("com.coloros.safecenter", "com.coloros.privacypermissionsentry.PermissionTopActivity"),
        )
        for (c in candidates) {
            if (runCatching { startActivity(Intent().setComponent(c)) }.isSuccess) return
        }
        toast("没找到自启动设置页，已打开应用详情，请在「耗电管理」里设置")
        openAppDetails()
    }

    private fun open(intent: Intent) {
        runCatching { startActivity(intent) }.onFailure { toast("无法打开该设置页：${it.message}") }
    }

    // ---------- 发送记录 ----------

    private fun renderRecords() {
        recordBox.removeAllViews()
        recordBox.addView(LinearLayout(this).apply {
            addView(button("刷新") { renderRecords() })
            addView(button("清空记录") { RecordStore.clear(this@MainActivity) })
        })
        val list = RecordStore.all(this).take(50)
        if (list.isEmpty()) recordBox.addView(hint("暂无记录"))
        list.forEach { r ->
            recordBox.addView(card().apply {
                addView(text("${DeviceStatus.formatTime(r.time)}  [${r.mode}]").apply { setTypeface(typeface, Typeface.BOLD) })
                addView(text("${r.sim} → ${r.to}${if (r.parts > 1) "（${r.parts} 段）" else ""}"))
                addView(text("发送：${r.sentSummary()}"))
                addView(text("回执：${r.deliverySummary()}"))
                addView(hint("发送时环境：${r.envAtSend}"))
            })
        }
    }

    // ---------- 手动测试发送 ----------

    private fun sendTest() {
        val sim = sims.firstOrNull { it.subId == simGroup.checkedRadioButtonId }
        val to = toInput.text.toString().trim().replace(" ", "")
        val body = bodyInput.text.toString()
        when {
            checkSelfPermission(Manifest.permission.SEND_SMS) != PackageManager.PERMISSION_GRANTED -> return toast("请先授予「发送短信」权限")
            sim == null -> return toast("请先选择发送卡")
            !to.matches(Regex("^\\+?\\d{3,20}$")) -> return toast("收件人号码格式不对")
            body.isBlank() -> return toast("短信内容不能为空")
        }
        prefs().edit().putString("to", to).apply()
        SmsSender.send(this, sim!!.subId, sim.label, to, body, "手动测试")
        toast("已提交发送，结果见发送记录")
        resetBody()
    }

    private fun resetBody() {
        bodyInput.setText("短信发送测试 ${DeviceStatus.formatTime(System.currentTimeMillis())}")
    }

    // ---------- UI 小工具 ----------

    companion object {
        /** Google's verification short code in Malaysia; any short code brings up the same dialog. */
        private const val SHORT_CODE = "96831"
    }

    private fun prefs() = getSharedPreferences("ui", MODE_PRIVATE)

    private fun dp(v: Int) = (v * resources.displayMetrics.density).toInt()

    private fun toast(msg: String) = Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()

    private fun sectionTitle(s: String) = TextView(this).apply {
        text = s
        textSize = 17f
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(Color.parseColor("#222222"))
        setPadding(0, dp(16), 0, dp(6))
    }

    private fun label(s: String) = TextView(this).apply {
        text = s
        textSize = 13f
        setTextColor(Color.GRAY)
        setPadding(0, dp(8), 0, 0)
    }

    private fun text(s: String) = TextView(this).apply {
        text = s
        textSize = 14f
        setTextColor(Color.parseColor("#222222"))
        setPadding(0, dp(3), 0, dp(3))
    }

    private fun hint(s: String) = TextView(this).apply {
        text = s
        textSize = 12f
        setTextColor(Color.parseColor("#888888"))
        setPadding(0, dp(4), 0, dp(4))
    }

    private fun button(s: String, onClick: () -> Unit) = Button(this).apply {
        text = s
        isAllCaps = false
        setOnClickListener { onClick() }
    }

    private fun card() = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(dp(12), dp(10), dp(12), dp(10))
        background = GradientDrawable().apply {
            setColor(Color.parseColor("#F4F5F7"))
            cornerRadius = dp(8).toFloat()
        }
        layoutParams = LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT,
        ).apply { bottomMargin = dp(8) }
    }
}
