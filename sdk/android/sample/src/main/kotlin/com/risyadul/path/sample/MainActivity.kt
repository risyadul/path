package com.risyadul.path.sample

import android.app.Activity
import android.os.Bundle
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ListView

/** In the `withPath` flavor taps and this screen are recorded by path-autocapture; buttons call the API directly. */
class MainActivity : Activity() {
    private var detailViews = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val actions =
            LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                addButton(R.string.sample_opt_in, "sample.opt_in") { SampleAnalytics.optIn() }
                addButton(R.string.sample_track, "sample.track") {
                    SampleAnalytics.track("Sample Button Tapped", mapOf("button" to "track"))
                }
                addButton(R.string.sample_screen, "sample.screen") {
                    detailViews++
                    SampleAnalytics.screen("Sample Detail", mapOf("visit" to detailViews))
                }
                addButton(R.string.sample_flush, "sample.flush") { SampleAnalytics.flush() }
                addButton(R.string.sample_opt_out, "sample.opt_out") { SampleAnalytics.optOut() }
                addButton(R.string.sample_replay_demo, "sample.replay_demo") {
                    SampleAnalytics.openReplayDemo(this@MainActivity)
                }
            }
        val rows = List(ROW_COUNT) { getString(R.string.sample_row, it + 1) }
        val list =
            ListView(this).apply {
                id = R.id.sample_list
                adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_list_item_1, rows)
                setOnItemClickListener { _, _, position, _ ->
                    SampleAnalytics.track("Sample Row Opened", mapOf("row" to position + 1))
                }
            }
        val root =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                // Keeps the buttons clear of the status bar when Android 15+ draws edge to edge.
                fitsSystemWindows = true
                addView(
                    actions,
                    LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT,
                        LinearLayout.LayoutParams.WRAP_CONTENT,
                    ),
                )
                addView(list, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
            }
        setContentView(root)
    }

    private fun LinearLayout.addButton(
        label: Int,
        elementId: String,
        onClick: () -> Unit,
    ) {
        val button = Button(context)
        button.setText(label)
        SampleAnalytics.tag(button, elementId)
        button.setOnClickListener { onClick() }
        addView(button, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
    }

    private companion object {
        const val ROW_COUNT = 60
    }
}
