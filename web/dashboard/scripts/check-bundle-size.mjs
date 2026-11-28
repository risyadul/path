import { readFile, rm } from "node:fs/promises"
import { gzipSync } from "node:zlib"

/** Initial JavaScript: everything the entry loads statically. */
const initialBudgetBytes = 150_000
/** Each lazily loaded route, with everything it loads on top of the initial JavaScript. */
const routeBudgetBytes = 300_000

const output = new URL("../dist/", import.meta.url)
const manifestPath = new URL(".vite/manifest.json", output)

/** @type {Record<string, { file: string, src?: string, name?: string, isEntry?: boolean, isDynamicEntry?: boolean, imports?: string[], dynamicImports?: string[] }>} */
const manifest = JSON.parse(await readFile(manifestPath, "utf8"))
const entry = "index.html"

if (!manifest[entry]?.isEntry) {
  throw new Error("Dashboard entry is missing from the Vite manifest")
}

/**
 * JavaScript files reachable from `key`, following static imports and,
 * when `dynamic` is set, dynamic imports too. Chunks in `stop` (already
 * loaded) are not entered.
 * @param {string} key
 * @param {{ dynamic: boolean, stop?: Set<string> }} options
 */
function closure(key, { dynamic, stop = new Set() }) {
  /** @type {Set<string>} */
  const visited = new Set(stop)
  /** @type {Set<string>} */
  const files = new Set()
  /** @param {string} current */
  const visit = (current) => {
    if (visited.has(current)) return
    visited.add(current)
    const chunk = manifest[current]
    if (!chunk) throw new Error(`Missing Vite manifest chunk: ${current}`)
    if (/\.(?:m?js)$/.test(chunk.file)) files.add(chunk.file)
    for (const imported of chunk.imports ?? []) visit(imported)
    if (dynamic)
      for (const imported of chunk.dynamicImports ?? []) visit(imported)
  }
  visit(key)
  return { files, visited }
}

/** @type {Map<string, number>} */
const sizes = new Map()
/** @param {Iterable<string>} files */
async function gzipTotal(files) {
  let total = 0
  for (const file of files) {
    if (!sizes.has(file)) {
      sizes.set(file, gzipSync(await readFile(new URL(file, output))).length)
    }
    total += sizes.get(file) ?? 0
  }
  return total
}

const format = (/** @type {number} */ bytes) => bytes.toLocaleString("en-US")

const { files: initial, visited: initialKeys } = closure(entry, {
  dynamic: false,
})
if (initial.size === 0) {
  throw new Error("Vite manifest contains no initial dashboard JavaScript")
}
const initialTotal = await gzipTotal(initial)
const failures = []
const lines = [
  `Initial JavaScript: ${format(initialTotal)} bytes gzip across ${initial.size} chunk(s) (limit ${format(initialBudgetBytes)} bytes)`,
]
if (initialTotal > initialBudgetBytes) failures.push("initial JavaScript")

const routes = Object.entries(manifest)
  .filter(
    ([, chunk]) => chunk.isDynamicEntry && chunk.src?.includes("src/routes/"),
  )
  .sort(([a], [b]) => a.localeCompare(b))

for (const [key, chunk] of routes) {
  const { files } = closure(key, { dynamic: true, stop: initialKeys })
  const total = await gzipTotal(files)
  const name = (chunk.src ?? key).replace(/^.*src\/routes\//, "")
  lines.push(
    `  route ${name}: ${format(total)} bytes gzip beyond the initial JavaScript (limit ${format(routeBudgetBytes)})`,
  )
  if (total > routeBudgetBytes) failures.push(`route ${name}`)
}

if (failures.length > 0) {
  console.error(lines.join("\n"))
  console.error(`Over budget: ${failures.join(", ")}`)
  process.exitCode = 1
} else {
  console.log(lines.join("\n"))
}

await rm(new URL(".vite/", output), { recursive: true, force: true })
