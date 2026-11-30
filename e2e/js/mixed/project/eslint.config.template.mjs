import fldlint from "__PLUGIN_URL__";
import * as parser from "__PARSER_URL__";

export default [
  fldlint.configs.recommended,
  { files: ["**/*.ts"], languageOptions: { parser } },
];
