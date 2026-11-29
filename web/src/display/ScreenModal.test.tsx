import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import Display from "./Display";
import { buildConfig, buildLive } from "./displayFixtures";
import type { ScreenCard } from "../types";

vi.mock("./CalendarView", () => ({
  default: () => <div data-testid="calendar-view" />,
}));

const fetchMock = vi.fn();

beforeEach(() => {
  fetchMock.mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

function card(overrides: Partial<ScreenCard> = {}): ScreenCard {
  return {
    title: "White cake",
    markdown: "## Ingredients\n\n- 2 cups flour\n- 1 cup sugar\n",
    source: "https://www.sallysbakingaddiction.com/white-cake/",
    at: "2026-11-29T15:00:00Z",
    ...overrides,
  };
}

function showing(screenCard: ScreenCard | null) {
  return { ...buildLive(buildConfig()), screen: screenCard };
}

function deleteCalls() {
  return fetchMock.mock.calls.filter(
    ([url, init]) => url === "/api/screen" && init?.method === "DELETE",
  );
}

describe("Display screen card", () => {
  test("no card means no dialog", () => {
    render(<Display live={showing(null)} />);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("a card opens a dialog named after its title with the title as a heading", () => {
    render(<Display live={showing(card())} />);
    const dialog = screen.getByRole("dialog", { name: "White cake" });
    expect(dialog).toBeTruthy();
    expect(screen.getByRole("heading", { name: "White cake" })).toBeTruthy();
  });

  test("renders headings, bullet lists, numbered lists and tables from the markdown", () => {
    const markdown = [
      "## Ingredients",
      "",
      "- 2 cups flour",
      "- 1 cup sugar",
      "",
      "## Steps",
      "",
      "1. Preheat the oven",
      "2. Mix everything",
      "",
      "| Pan | Time |",
      "| --- | --- |",
      "| 9 inch | 30 min |",
    ].join("\n");
    render(<Display live={showing(card({ markdown }))} />);
    expect(screen.getByRole("heading", { name: "Ingredients" })).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Steps" })).toBeTruthy();
    const items = screen.getAllByRole("listitem").map((li) => li.textContent);
    expect(items).toEqual(["2 cups flour", "1 cup sugar", "Preheat the oven", "Mix everything"]);
    const dialog = screen.getByRole("dialog");
    expect(dialog.querySelector("ul")?.textContent).toContain("2 cups flour");
    expect(dialog.querySelector("ol")?.textContent).toContain("Preheat the oven");
    expect(screen.getByRole("columnheader", { name: "Pan" })).toBeTruthy();
    expect(screen.getByRole("cell", { name: "30 min" })).toBeTruthy();
  });

  test("raw HTML in the markdown shows as text, not elements", () => {
    render(<Display live={showing(card({ markdown: "Some <b>bold</b> text\n\n<script>alert(1)</script>" }))} />);
    const dialog = screen.getByRole("dialog");
    expect(dialog.querySelector("b")).toBeNull();
    expect(dialog.querySelector("script")).toBeNull();
    expect(dialog.textContent).toContain("Some <b>bold</b> text");
  });

  test("links show their text but do not navigate", () => {
    render(<Display live={showing(card({ markdown: "See [the original](https://example.com/cake)." }))} />);
    const dialog = screen.getByRole("dialog");
    expect(dialog.textContent).toContain("the original");
    expect(dialog.querySelector("a")).toBeNull();
    expect(dialog.querySelector("[href]")).toBeNull();
  });

  test("images load through the screen image proxy", () => {
    render(<Display live={showing(card({ markdown: "![The cake](https://img.example.com/cake.jpg?w=800&h=600)" }))} />);
    const img = screen.getByRole("img", { name: "The cake" }) as HTMLImageElement;
    expect(img.getAttribute("src")).toBe(
      `/api/screen/image?url=${encodeURIComponent("https://img.example.com/cake.jpg?w=800&h=600")}`,
    );
    expect(img.getAttribute("loading")).toBe("lazy");
  });

  test("images that are not http or https render nothing", () => {
    render(
      <Display
        live={showing(card({ markdown: "![local](file:///etc/passwd)\n\n![data](data:image/png;base64,AAAA)\n\n![rel](/cake.jpg)" }))}
      />,
    );
    expect(screen.getByRole("dialog").querySelector("img")).toBeNull();
  });

  test("an image that fails to load disappears", () => {
    render(<Display live={showing(card({ markdown: "![The cake](https://img.example.com/cake.jpg)" }))} />);
    fireEvent.error(screen.getByRole("img", { name: "The cake" }));
    expect(screen.queryByRole("img", { name: "The cake" })).toBeNull();
  });

  test("an image that failed on one card still shows on the next card", () => {
    const { rerender } = render(
      <Display live={showing(card({ markdown: "![Cake](https://img.example.com/cake.jpg)" }))} />,
    );
    fireEvent.error(screen.getByRole("img", { name: "Cake" }));
    rerender(
      <Display
        live={showing(
          card({
            title: "Pancakes",
            markdown: "![Cake](https://img.example.com/pancakes.jpg)",
            at: "2026-11-29T15:05:00Z",
          }),
        )}
      />,
    );
    expect(screen.getByRole("img", { name: "Cake" })).toBeTruthy();
  });

  test("a list of six or more short items flows into columns", () => {
    const markdown = ["- flour", "- sugar", "- eggs", "- milk", "- butter", "- salt"].join("\n");
    render(<Display live={showing(card({ markdown }))} />);
    const list = screen.getByRole("dialog").querySelector("ul")!;
    expect(list.classList.contains("screen-list-columns")).toBe(true);
  });

  test("a list of five items stays a single column", () => {
    const markdown = ["- flour", "- sugar", "- eggs", "- milk", "- butter"].join("\n");
    render(<Display live={showing(card({ markdown }))} />);
    const list = screen.getByRole("dialog").querySelector("ul")!;
    expect(list.classList.contains("screen-list-columns")).toBe(false);
  });

  test("the close button has focus when a card opens", () => {
    render(<Display live={showing(card())} />);
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Close" }));
  });

  test("the card is a modal dialog", () => {
    render(<Display live={showing(card())} />);
    expect(screen.getByRole("dialog").getAttribute("aria-modal")).toBe("true");
  });

  test("shows the source's hostname as plain text", () => {
    render(<Display live={showing(card())} />);
    const dialog = screen.getByRole("dialog");
    expect(dialog.textContent).toContain("Source: sallysbakingaddiction.com");
    expect(dialog.querySelector("a")).toBeNull();
  });

  test("a card without a source shows no source line", () => {
    render(<Display live={showing(card({ source: undefined }))} />);
    expect(screen.getByRole("dialog").textContent).not.toContain("Source:");
  });

  test("tapping the close button hides the card and closes it on the server", () => {
    render(<Display live={showing(card())} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(deleteCalls()).toHaveLength(1);
  });

  test("pressing Escape hides the card and closes it on the server", () => {
    render(<Display live={showing(card())} />);
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(deleteCalls()).toHaveLength(1);
  });

  test("tapping the backdrop leaves the card open", () => {
    render(<Display live={showing(card())} />);
    const backdrop = screen.getByRole("dialog").parentElement!;
    fireEvent.click(backdrop);
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(deleteCalls()).toHaveLength(0);
  });

  test("the card stays closed even if the server refuses the close", async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ error: "nope" }), { status: 500 }));
    const { rerender } = render(<Display live={showing(card())} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    await act(async () => {});
    rerender(<Display live={showing(card())} />);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("a newer card arriving after a close opens again", () => {
    const { rerender } = render(<Display live={showing(card())} />);
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    rerender(<Display live={showing(card({ title: "Pancakes", at: "2026-11-29T15:05:00Z" }))} />);
    expect(screen.getByRole("dialog", { name: "Pancakes" })).toBeTruthy();
  });

  test("a new card replaces the one being shown", () => {
    const { rerender } = render(<Display live={showing(card())} />);
    rerender(
      <Display
        live={showing(card({ title: "Pancakes", markdown: "- 1 egg", at: "2026-11-29T15:05:00Z" }))}
      />,
    );
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByRole("dialog", { name: "Pancakes" }).textContent).toContain("1 egg");
  });
});
