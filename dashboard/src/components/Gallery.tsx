import { useState } from "react";
import { COMPONENT_EXAMPLES } from "./examples";
import { Card, Input, PageHeader, SegmentedTabs } from "./index";

// Development-only components gallery (#/components, #862). Never included in
// production builds (imported lazily behind import.meta.env.DEV in App.tsx).
export default function ComponentsGallery() {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [query, setQuery] = useState("");
  const needle = query.trim().toLowerCase();
  const shown = needle
    ? COMPONENT_EXAMPLES.filter(
        (c) =>
          c.name.toLowerCase().includes(needle) ||
          c.exports.some((e) => e.toLowerCase().includes(needle)),
      )
    : COMPONENT_EXAMPLES;

  return (
    <main className="page-shell" data-theme={theme} style={{ padding: 24, maxWidth: 1100, margin: "0 auto" }}>
      <PageHeader
        title="Components Gallery (Dev)"
        subtitle={`${COMPONENT_EXAMPLES.length} groups covering all shared components`}
        actions={
          <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
            <Input
              aria-label="Filter components"
              placeholder="Filter components..."
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <SegmentedTabs
              compact
              kind="buttons"
              label="Gallery theme"
              value={theme}
              onChange={(v) => setTheme(v === "light" ? "light" : "dark")}
              items={[
                { id: "dark", label: "Dark" },
                { id: "light", label: "Light" },
              ]}
            />
          </div>
        }
      />
      <div style={{ display: "grid", gap: 16 }}>
        {shown.map((ex) => (
          <Card key={ex.name} title={ex.name} description={ex.exports.join(", ")}>
            {ex.render()}
          </Card>
        ))}
      </div>
    </main>
  );
}
