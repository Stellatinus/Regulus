import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import * as components from "./index";
import { COMPONENT_EXAMPLES } from "./examples";
import ComponentsGallery from "./Gallery";

// Non-component utilities exported from components/index.ts.
const NON_COMPONENT_EXPORTS = new Set(["useMediaQuery", "NARROW", "copyText", "useModal", "icons"]);

describe("ComponentsGallery (#862)", () => {
  it("covers every component exported by components/index.ts", () => {
    const documented = new Set(COMPONENT_EXAMPLES.flatMap((e) => e.exports));
    const missing: string[] = [];
    for (const key of Object.keys(components)) {
      if (NON_COMPONENT_EXPORTS.has(key)) continue;
      if (!documented.has(key)) missing.push(key);
    }
    expect(missing).toEqual([]);
  });

  it("renders all component groups in the gallery", () => {
    render(<ComponentsGallery />);
    expect(screen.getByRole("heading", { name: "Components Gallery (Dev)" })).toBeInTheDocument();
    for (const ex of COMPONENT_EXAMPLES) {
      expect(screen.getAllByText(ex.name).length).toBeGreaterThan(0);
    }
  });
});
