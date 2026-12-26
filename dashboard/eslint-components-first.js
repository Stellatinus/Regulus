// The components-first rule in the editor and in `make lint` (AGENTS.md,
// docs/design-system.md, #861): outside src/components/ a page does not write
// what a component already is. src/components-first.lint.test.ts holds the
// examples each rule must refuse and accept.

// The elements only a component writes, and what to use instead.
const ELEMENTS = {
  button: "<Button> (variant bare for a card that is one big button)",
  input: "<Input>, <Checkbox>, <Radio> or <Switch>",
  select: "<Select>",
  textarea: "<Textarea>",
  label: "<Field> (or <Checkbox>, <Radio>)",
  table: "<Table>",
  dialog: "<Dialog>, <Modal> or <NativeDialog>",
};

// The class names a component owns: a page that writes one draws the component by hand.
const CLASSES = {
  panel: '<Card variant="panel">',
  "settings-card": "<Card>",
  "settings-card-head": "<Card>",
  note: '<Notice look="note">',
  callout: '<Notice look="callout">',
  notice: "<Notice box>",
  "row-actions": "<Row actions>, <Table actions> or <RowActions>",
  "dialog-actions": "<DialogActions> or <Dialog>",
  "status-pill": '<StatusBadge variant="pill">',
  "upd-pill": '<StatusBadge variant="pill"> or "soft"',
  "pkg-tag": '<StatusBadge variant="tag">',
  "badge-role": '<StatusBadge variant="role">',
  "section-header": "<PageHeader>",
  "empty-state": "<EmptyState>",
  "catalog-icon": "<CatalogIcon>",
  "apps-grid": "<CardGrid>",
  "account-avatar": '<Avatar size="sm">',
  hint: "<Hint>",
  "store-note": '<Hint variant="section">',
  "store-note-inline": '<Hint variant="fine">',
  "update-progress-box": "<ProgressBar>",
  "progress-track": "<ProgressBar>",
  "progress-fill": "<ProgressBar>",
  "dot-indicator": "<Dot>",
};

// The class names in a piece of the source of a className: a string or a chunk of a template.
function classNames(node) {
  const text = node.type === "Literal" ? node.value : node.value.cooked;
  return typeof text === "string" ? text.split(/\s+/) : [];
}

const rawElement = {
  meta: { type: "problem", schema: [], messages: { raw: "A page does not write <{{name}}>: use {{use}} from ./components." } },
  create: (context) => ({
    JSXOpeningElement(node) {
      const name = node.name.type === "JSXIdentifier" ? node.name.name : "";
      if (Object.hasOwn(ELEMENTS, name)) context.report({ node, messageId: "raw", data: { name, use: ELEMENTS[name] } });
    },
  }),
};

const ownedClass = {
  meta: { type: "problem", schema: [], messages: { owned: 'The class "{{name}}" belongs to a component: use {{use}} from ./components.' } },
  create: (context) => {
    const check = (node) => {
      for (const name of classNames(node)) {
        if (Object.hasOwn(CLASSES, name)) context.report({ node, messageId: "owned", data: { name, use: CLASSES[name] } });
      }
    };
    return {
      "JSXAttribute[name.name='className'] Literal": check,
      "JSXAttribute[name.name='className'] TemplateElement": check,
    };
  },
};

// An inline style is for a value only the running page knows (a position, the
// colour of a series). It needs a comment that says so, on one of the three
// lines above it or on its own line; spacing and text looks have Box, Row,
// Stack and Text.
const inlineStyle = {
  meta: { type: "problem", schema: [], messages: { style: "An inline style needs a comment saying why (a computed value); for spacing and text use <Box>, <Row>, <Stack> or <Text> from ./components." } },
  create: (context) => ({
    "JSXAttribute[name.name='style']"(node) {
      const line = node.loc.start.line;
      const explained = context.sourceCode.getAllComments().some((c) => c.loc.end.line >= line - 3 && c.loc.start.line <= line);
      if (!explained) context.report({ node, messageId: "style" });
    },
  }),
};

export default { rules: { "raw-element": rawElement, "owned-class": ownedClass, "inline-style": inlineStyle } };
