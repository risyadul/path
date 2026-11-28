package com.risyadul.path.autocapture

import com.networknt.schema.InputFormat
import com.networknt.schema.JsonSchema
import com.networknt.schema.JsonSchemaFactory
import com.networknt.schema.SchemaLocation
import com.networknt.schema.SchemaValidatorsConfig
import com.networknt.schema.SpecVersion
import java.io.File

/** Copy of path-core's test helper. Reads the shared wire contract from the repository's spec directory (test-only). */
object SpecFiles {
    private const val SCHEMA_ID_PREFIX = "https://github.com/risyadul/path/spec/schema/v1/"

    val dir: File =
        File(checkNotNull(System.getProperty("path.specDir")) { "path.specDir system property is not set" })

    private val factory: JsonSchemaFactory by lazy {
        val local = File(dir, "schema/v1").toURI().toString().let { if (it.endsWith("/")) it else "$it/" }
        JsonSchemaFactory.getInstance(SpecVersion.VersionFlag.V202012) { builder ->
            builder.schemaMappers { mappers -> mappers.mapPrefix(SCHEMA_ID_PREFIX, local) }
        }
    }

    private val config: SchemaValidatorsConfig by lazy {
        SchemaValidatorsConfig.builder().formatAssertionsEnabled(true).build()
    }

    private val schemas = HashMap<String, JsonSchema>()

    fun fixture(name: String): String = File(dir, "fixtures/$name").readText()

    /** Validation errors of [json] against `schema/v1/<path>`; empty when valid. */
    @Synchronized
    fun errors(
        path: String,
        json: String,
    ): List<String> {
        val schema = schemas.getOrPut(path) { factory.getSchema(SchemaLocation.of(SCHEMA_ID_PREFIX + path), config) }
        return schema.validate(json, InputFormat.JSON).map { it.toString() }
    }
}
