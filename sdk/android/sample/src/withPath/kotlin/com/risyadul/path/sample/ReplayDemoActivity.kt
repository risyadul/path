package com.risyadul.path.sample

import android.app.Activity
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import android.widget.Button
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.risyadul.path.Path
import com.risyadul.path.autocapture.PathScreen
import com.risyadul.path.autocapture.pathId
import com.risyadul.path.replay.optInReplay
import com.risyadul.path.replay.optOutReplay
import com.risyadul.path.replay.pathUnmask

/**
 * Exercises replay fidelity and masking: images, a scrolling RecyclerView, text and password
 * inputs, a WebView and an explicitly unmasked label. Replay records only after both
 * `Path.optIn()` and `Path.optInReplay()`, when remote config enables and samples the session.
 */
@PathScreen("Replay Demo")
class ReplayDemoActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val padding = dp(PADDING_DP)
        val root =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(padding, padding, padding, padding)
                // Adds the system bar insets to the padding on Android 15+ edge-to-edge windows.
                fitsSystemWindows = true
            }
        root.addView(consentButtons(), matchWidth())
        root.addView(header(), matchWidth())
        root.addView(
            TextView(this).apply {
                setText(R.string.replay_public_label)
                pathUnmask()
            },
            matchWidth(),
        )
        root.addView(TextView(this).apply { setText(R.string.replay_balance) }, matchWidth())
        root.addView(
            EditText(this).apply {
                setHint(R.string.replay_email_hint)
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS
                pathId("replay.email")
            },
            matchWidth(),
        )
        root.addView(
            EditText(this).apply {
                setHint(R.string.replay_password_hint)
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                pathUnmask() // Ignored: password fields are always masked.
            },
            matchWidth(),
        )
        root.addView(
            WebView(this).apply {
                loadDataWithBaseURL(null, getString(R.string.replay_webview_html), "text/html", "utf-8", null)
            },
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(WEB_HEIGHT_DP)),
        )
        root.addView(
            RecyclerView(this).apply {
                id = R.id.replay_list
                layoutManager = LinearLayoutManager(this@ReplayDemoActivity)
                adapter = ShipmentAdapter()
            },
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f),
        )
        setContentView(root)
    }

    private fun consentButtons(): View =
        LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(
                Button(context).apply {
                    setText(R.string.sample_opt_in)
                    setOnClickListener { Path.optIn() }
                },
                weighted(),
            )
            addView(
                Button(context).apply {
                    setText(R.string.replay_opt_in)
                    setOnClickListener { Path.optInReplay() }
                },
                weighted(),
            )
            addView(
                Button(context).apply {
                    setText(R.string.replay_opt_out)
                    setOnClickListener { Path.optOutReplay() }
                },
                weighted(),
            )
        }

    private fun header(): View =
        LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            addView(
                ImageView(context).apply {
                    setImageDrawable(banner(BLUE, GREEN))
                },
                LinearLayout.LayoutParams(dp(BANNER_DP), dp(BANNER_DP)),
            )
            addView(
                ImageView(context).apply {
                    setImageResource(android.R.drawable.ic_menu_compass)
                    pathUnmask()
                },
                LinearLayout.LayoutParams(dp(BANNER_DP), dp(BANNER_DP)),
            )
            addView(
                TextView(context).apply {
                    setText(R.string.replay_title)
                    textSize = TITLE_SP
                },
            )
        }

    private fun banner(
        start: Int,
        end: Int,
    ) = GradientDrawable(GradientDrawable.Orientation.TL_BR, intArrayOf(start, end)).apply {
        cornerRadius = dp(CORNER_DP).toFloat()
    }

    private fun matchWidth() =
        LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)

    private fun weighted() = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f)

    private fun dp(value: Int): Int = (value * resources.displayMetrics.density).toInt()

    private class ShipmentHolder(
        val row: LinearLayout,
        val icon: ImageView,
        val label: TextView,
    ) : RecyclerView.ViewHolder(row)

    private inner class ShipmentAdapter : RecyclerView.Adapter<ShipmentHolder>() {
        override fun onCreateViewHolder(
            parent: ViewGroup,
            viewType: Int,
        ): ShipmentHolder {
            val icon = ImageView(parent.context)
            val label = TextView(parent.context).apply { setPadding(dp(CORNER_DP), 0, 0, 0) }
            val row =
                LinearLayout(parent.context).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    setPadding(0, dp(ROW_PADDING_DP), 0, dp(ROW_PADDING_DP))
                    addView(icon, LinearLayout.LayoutParams(dp(ROW_ICON_DP), dp(ROW_ICON_DP)))
                    addView(label)
                    layoutParams =
                        RecyclerView.LayoutParams(
                            ViewGroup.LayoutParams.MATCH_PARENT,
                            ViewGroup.LayoutParams.WRAP_CONTENT,
                        )
                }
            return ShipmentHolder(row, icon, label)
        }

        override fun onBindViewHolder(
            holder: ShipmentHolder,
            position: Int,
        ) {
            val hue = (position * HUE_STEP) % FULL_CIRCLE
            holder.icon.setImageDrawable(
                banner(Color.HSVToColor(floatArrayOf(hue, SATURATION, BRIGHTNESS)), Color.WHITE),
            )
            holder.label.text = getString(R.string.replay_row, position + 1)
        }

        override fun getItemCount(): Int = ROWS
    }

    private companion object {
        const val ROWS = 100
        const val PADDING_DP = 12
        const val CORNER_DP = 8
        const val ROW_PADDING_DP = 6
        const val SATURATION = 0.6f
        const val BRIGHTNESS = 0.9f
        const val BLUE = 0xFF1E88E5.toInt()
        const val GREEN = 0xFF43A047.toInt()
        const val WEB_HEIGHT_DP = 120
        const val BANNER_DP = 48
        const val ROW_ICON_DP = 40
        const val TITLE_SP = 18f
        const val HUE_STEP = 37f
        const val FULL_CIRCLE = 360f
    }
}
