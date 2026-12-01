// Checks the two ESLint blocks that keep a relative spec and an absolute spec
// apart, by linting a line of each kind under a spec's filename. The lint
// script runs it, so a rule that stops firing fails the gate.
import process from "node:process";
import { ESLint } from "eslint";

const eslint = new ESLint();

const cases = [
  {
    name: "a date literal in a relative spec",
    file: "tests/x.relative.spec.ts",
    text: 'export const held = "2026-10-05";\n',
    rule: "no-restricted-syntax",
  },
  {
    name: "a date in a template string in a relative spec",
    file: "tests/x.relative.spec.ts",
    text: "export const held = `2026-10-05`;\n",
    rule: "no-restricted-syntax",
  },
  {
    name: "a date through relDay in a relative spec",
    file: "tests/x.relative.spec.ts",
    text: 'import { relDay } from "../helpers/relative";\nexport const held = () => relDay("2026-10-05");\n',
    rule: null,
  },
  {
    name: "a fixture read in a relative spec",
    file: "tests/x.relative.spec.ts",
    text: 'import fs from "node:fs";\nexport const read = fs.readFileSync;\n',
    rule: "no-restricted-imports",
  },
  {
    name: "the relative helper in an absolute spec",
    file: "tests/x.spec.ts",
    text: 'import { relDay } from "../helpers/relative";\nexport const day = relDay;\n',
    rule: "no-restricted-imports",
  },
  {
    name: "a date literal in an absolute spec",
    file: "tests/x.spec.ts",
    text: 'export const held = "2026-10-05";\n',
    rule: null,
  },
];

let failed = false;
for (const c of cases) {
  const [result] = await eslint.lintText(c.text, { filePath: c.file });
  const rules = result.messages.map((m) => m.ruleId);
  const ok = c.rule === null ? rules.length === 0 : rules.includes(c.rule);
  if (!ok) {
    failed = true;
    process.stderr.write(
      `${c.name}: reported [${rules.join(", ")}], want ${c.rule ?? "nothing"}\n`,
    );
  }
}
process.exit(failed ? 1 : 0);
