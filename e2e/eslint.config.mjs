// Correctness rules only; Prettier owns formatting.
import js from "@eslint/js";
import { defineConfig, globalIgnores } from "eslint/config";
import tseslint from "typescript-eslint";

export default defineConfig([
  globalIgnores(["gen/**", "test-results/**", "playwright-report/**"]),
  js.configs.recommended,
  ...tseslint.configs.recommended,
  // A relative spec writes every date through relDay and leaves its statement
  // to relStmt. An absolute spec uses neither helper. lint-rules.test.mjs
  // checks both blocks.
  {
    files: ["tests/**/*.relative.spec.ts"],
    rules: {
      "no-restricted-syntax": [
        "error",
        {
          selector:
            "Literal[value=/^\\d{4}-\\d{2}-\\d{2}/]:not(CallExpression[callee.name='relDay'] > Literal)",
          message: "A relative spec writes a date through relDay().",
        },
        {
          selector: "TemplateElement[value.raw=/^\\d{4}-\\d{2}-\\d{2}/]",
          message: "A relative spec writes a date through relDay().",
        },
      ],
      "no-restricted-imports": [
        "error",
        {
          paths: ["node:fs", "node:path", "fs", "path"].map((name) => ({
            name,
            message: "A relative spec loads its statement through relStmt().",
          })),
        },
      ],
    },
  },
  {
    files: ["tests/**/*.spec.ts"],
    ignores: ["tests/**/*.relative.spec.ts"],
    rules: {
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            {
              group: ["**/helpers/relative"],
              message:
                "Only a relative spec, named *.relative.spec.ts, moves its dates.",
            },
          ],
        },
      ],
    },
  },
]);
