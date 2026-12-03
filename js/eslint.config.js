import eslint from "@eslint/js";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: ["**/dist/**", "**/node_modules/**", "**/testdata/**", "**/.jssg-tests/**", "**/.jssg-tests-tsx/**"] },
  eslint.configs.recommended,
  tseslint.configs.recommendedTypeChecked,
  {
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
  },
  {
    files: ["**/*.js", "**/*.mjs", "**/*.cjs"],
    extends: [tseslint.configs.disableTypeChecked],
    languageOptions: {
      // Plain Node scripts; declared by hand to avoid the extra `globals` dependency.
      globals: { console: "readonly", process: "readonly", URL: "readonly", Buffer: "readonly", performance: "readonly" },
    },
  },
);
