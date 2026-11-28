package com.risyadul.path.sample

import android.app.Activity
import android.os.Bundle
import android.widget.ArrayAdapter
import android.widget.ListView

class MainActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val rows = List(ROW_COUNT) { getString(R.string.sample_row, it + 1) }
        val list =
            ListView(this).apply {
                id = R.id.sample_list
                adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_list_item_1, rows)
            }
        setContentView(list)
    }

    private companion object {
        const val ROW_COUNT = 60
    }
}
