import axe from "axe-core"
import { expect } from "vitest"

/** Runs axe on the document; colour contrast needs real layout, so it is checked in the design tokens instead. */
export async function expectNoAxeViolations(root: Element = document.body) {
  const { violations } = await axe.run(root, {
    rules: { "color-contrast": { enabled: false } },
  })
  expect(
    violations.map(
      ({ id, nodes }) => `${id}: ${nodes.map((n) => n.html).join(", ")}`,
    ),
  ).toEqual([])
}
