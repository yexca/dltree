// Project rules for Oxlint that no built-in rule covers.

const utility =
  "(?:bg|text|border(?:-[trblxyse])?|divide|outline|ring(?:-offset)?|shadow|fill|stroke|from|via|to|decoration|accent|caret|placeholder)";
const palette =
  "(?:(?:slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose)-\\d{2,3}|white|black)";
const literalColor = "\\[(?:#|(?:rgb|hsl|hwb|lab|lch|oklab|oklch)a?\\((?!var\\())";
const rawColor = new RegExp(`(?:^|[\\s:!])${utility}-(?:${palette}(?![\\w-])|${literalColor})`);

/** A palette class or a literal color skips dark mode and says nothing about meaning. */
const semanticColors = {
  meta: {
    type: "problem",
    docs: { description: "Class names use the semantic color tokens of tailwind.config.cjs." },
  },
  create(context) {
    const check = (node, text) => {
      const match = rawColor.exec(text);
      if (!match) return;
      context.report({
        node,
        message: `Use a semantic color token instead of \`${match[0].trim().replace(/^[:!]/, "")}\`, such as text-muted-foreground or bg-success-surface; tailwind.config.cjs lists them (docs/design/web-ui.md#visual-direction).`,
      });
    };
    return {
      Literal(node) {
        if (typeof node.value === "string") check(node, node.value);
      },
      TemplateElement(node) {
        check(node, node.value.raw);
      },
    };
  },
};

export default {
  meta: { name: "dltree" },
  rules: { "semantic-colors": semanticColors },
};
