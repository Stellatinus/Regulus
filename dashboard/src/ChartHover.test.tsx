import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Chart } from "./Chart";
import { ChartHover, nearest, type HoverSample } from "./ChartHover";

const samples: HoverSample[] = [0, 0.5, 1].map((x, i) => ({ at: Date.UTC(2026, 0, 1, 12, i), x, text: `${i * 10} MB/s`, marks: [{ y: 1 - x }] }));

// jsdom has no layout: give the plot a width so the pointer position means something.
function sized(el: HTMLElement, width = 200) {
  el.getBoundingClientRect = () => ({ left: 0, top: 0, right: width, bottom: 50, width, height: 50, x: 0, y: 0, toJSON: () => ({}) });
  return el;
}

describe("nearest", () => {
  it("picks the sample closest to the position", () => {
    expect(nearest(samples, 0.1)).toBe(0);
    expect(nearest(samples, 0.4)).toBe(1);
    expect(nearest(samples, 0.9)).toBe(2);
  });
});

describe("ChartHover (#615)", () => {
  it("draws a dashed line, a mark and the value with its time under the pointer, and removes them when it leaves", () => {
    const { container } = render(<ChartHover samples={samples} title="Network" className="plot"><svg /></ChartHover>);
    const plot = sized(screen.getByRole("group", { name: "Network" }));
    expect(container.querySelector(".chart-cursor")).toBeNull();
    fireEvent.pointerMove(plot, { clientX: 100 });
    expect(container.querySelector(".chart-cursor")).toHaveStyle({ left: "50%" });
    expect(container.querySelectorAll(".chart-mark")).toHaveLength(1);
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("10 MB/s");
    expect(container.querySelector(".chart-tip-time")?.textContent).toBe(new Date(samples[1].at).toLocaleTimeString());
    fireEvent.pointerMove(plot, { clientX: 190 });
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("20 MB/s");
    fireEvent.pointerLeave(plot);
    expect(container.querySelector(".chart-cursor")).toBeNull();
    expect(container.querySelector(".chart-tip")).toBeNull();
  });

  it("works from the keyboard and reads the value out for screen readers", () => {
    const { container } = render(<ChartHover samples={samples} title="Network"><svg /></ChartHover>);
    const plot = screen.getByRole("group", { name: "Network" });
    expect(plot).toHaveAttribute("tabindex", "0");
    expect(plot).toHaveAccessibleDescription("Use the left and right arrow keys to read the value at each point.");
    fireEvent.keyDown(plot, { key: "ArrowLeft" });
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("20 MB/s"); // from the end
    fireEvent.keyDown(plot, { key: "ArrowLeft" });
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("10 MB/s");
    expect(container.querySelector("[aria-live]")?.textContent).toContain("10 MB/s");
    fireEvent.keyDown(plot, { key: "Home" });
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("0 MB/s");
    fireEvent.keyDown(plot, { key: "Escape" });
    expect(container.querySelector(".chart-tip")).toBeNull();
  });

  it("marks every series on the chart's point, and says when the value is an average of a bucket", () => {
    const { container } = render(
      <Chart
        title="Traffic"
        times={[0, 60_000, 120_000]}
        series={[
          { label: "In", values: [1, 3, 2] },
          { label: "Out", values: [2, 2, null] },
        ]}
        formatValue={(v) => `${v}u`}
        windowMs={120_000}
        averaged
      />,
    );
    const plot = sized(screen.getByRole("group", { name: "Traffic" }));
    fireEvent.pointerMove(plot, { clientX: 100 });
    expect(container.querySelectorAll(".chart-mark")).toHaveLength(2);
    expect(container.querySelector(".chart-tip-value")).toHaveTextContent("In: 3u, Out: 2u");
    expect(container.querySelector(".chart-tip-note")).toHaveTextContent("average over the interval");
    fireEvent.pointerMove(plot, { clientX: 200 });
    expect(container.querySelectorAll(".chart-mark")).toHaveLength(1); // no value for Out there
  });
});
