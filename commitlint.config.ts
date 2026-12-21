import type { UserConfig } from "@commitlint/types";
import { RuleConfigSeverity } from "@commitlint/types";

const MERGE_OR_AUTOSQUASH_PATTERN = /^(Merge |(amend|fixup|squash)! )/;
const REVERT_BODY_PATTERN = /^This reverts commit [0-9a-f]{7,40}\.$/;

const config: UserConfig = {
  extends: ["@commitlint/config-conventional"],
  // The default ignores also skip git's `Revert "..."` message, which must be
  // rewritten as a `revert:` subject instead.
  defaultIgnores: false,
  ignores: [(message) => MERGE_OR_AUTOSQUASH_PATTERN.test(message)],
  plugins: [
    {
      rules: {
        "body-empty-except-revert": ({ type, body }) => [
          !body || (type === "revert" && REVERT_BODY_PATTERN.test(body.trim())),
          "only a revert may have a body, and only `This reverts commit <sha>.`",
        ],
      },
    },
  ],
  rules: {
    "header-case": [RuleConfigSeverity.Error, "always", "lower-case"],
    "header-max-length": [RuleConfigSeverity.Error, "always", 72],
    "scope-empty": [RuleConfigSeverity.Error, "always"],
    "body-empty-except-revert": [RuleConfigSeverity.Error, "always"],
  },
};

export default config;
