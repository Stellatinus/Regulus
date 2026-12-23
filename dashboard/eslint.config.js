import js from "@eslint/js";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";
import componentsFirst from "./eslint-components-first.js";

export default tseslint.config(
  { ignores: ["node_modules", "../internal/webui/dist"] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: { globals: globals.browser },
    plugins: { "react-hooks": reactHooks },
    rules: reactHooks.configs.recommended.rules,
  },
  {
    // Components first (#861): only the components write their own markup.
    files: ["src/**/*.tsx"],
    ignores: ["src/components/**", "src/**/*.test.tsx"],
    plugins: { regulus: componentsFirst },
    rules: { "regulus/raw-element": "error", "regulus/owned-class": "error", "regulus/inline-style": "error" },
  },
);
