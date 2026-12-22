import { describe, expect, it } from "vitest";

import {
  defaultWorksState,
  pagerItems,
  parseWorksQuery,
  serializeWorksQuery,
  updateWorksState,
  worksApiQuery,
  worksFilterKey,
  type WorksState,
} from "./urlState";

describe("parseWorksQuery", () => {
  it("gives the defaults for an empty query", () => {
    expect(parseWorksQuery("")).toEqual(defaultWorksState);
    expect(parseWorksQuery("?")).toEqual(defaultWorksState);
  });

  it("reads every field", () => {
    const state = parseWorksQuery(
      "?q=Example+title&status=removed&type=Voice&circle=Example%20circle&voiceActor=Example+VA+1&download=partial&sort=size&order=desc&page=3&pageSize=100&work=RJ01000001",
    );
    expect(state).toEqual({
      q: "Example title",
      status: "removed",
      type: "Voice",
      circle: "Example circle",
      voiceActor: "Example VA 1",
      download: "partial",
      sort: "size",
      order: "desc",
      page: 3,
      pageSize: 100,
      work: "RJ01000001",
    });
  });

  it("falls back to defaults for invalid values", () => {
    const state = parseWorksQuery("?status=gone&sort=random&order=up&page=-2&pageSize=33&type=%20%20&download=some");
    expect(state.status).toBe("active");
    expect(state.download).toBeNull();
    expect(state.sort).toBe("code");
    expect(state.order).toBe("asc");
    expect(state.page).toBe(1);
    expect(state.pageSize).toBe(50);
    expect(state.type).toBeNull();
  });

  it("treats page 0 and non-numeric pages as page 1", () => {
    expect(parseWorksQuery("?page=0").page).toBe(1);
    expect(parseWorksQuery("?page=2x").page).toBe(1);
    expect(parseWorksQuery("?page=99999999999999999999").page).toBe(1);
  });

  it("defaults the order by sort", () => {
    expect(parseWorksQuery("?sort=updated").order).toBe("desc");
    expect(parseWorksQuery("?sort=updated&order=asc").order).toBe("asc");
    expect(parseWorksQuery("?sort=title").order).toBe("asc");
  });

  it("keeps the search text as typed", () => {
    expect(parseWorksQuery("?q=%20a%20b%20").q).toBe(" a b ");
  });
});

describe("serializeWorksQuery", () => {
  it("leaves every default out", () => {
    expect(serializeWorksQuery(defaultWorksState)).toBe("");
    expect(serializeWorksQuery({ ...defaultWorksState, sort: "updated", order: "desc" })).toBe("?sort=updated");
  });

  it("writes the order only when it differs from the sort's default", () => {
    expect(serializeWorksQuery({ ...defaultWorksState, order: "desc" })).toBe("?order=desc");
    expect(serializeWorksQuery({ ...defaultWorksState, sort: "updated", order: "asc" })).toBe(
      "?sort=updated&order=asc",
    );
  });

  it("drops blank search text", () => {
    expect(serializeWorksQuery({ ...defaultWorksState, q: "   " })).toBe("");
  });

  it("round-trips through the parser", () => {
    const states: WorksState[] = [
      defaultWorksState,
      {
        q: "Example & title?",
        status: "all",
        type: "Voice",
        circle: "Example circle",
        voiceActor: "Example VA 2",
        download: "active",
        sort: "saleDate",
        order: "desc",
        page: 7,
        pageSize: 25,
        work: "RJ01000123",
      },
      { ...defaultWorksState, sort: "updated", order: "desc", page: 2 },
    ];
    for (const state of states) {
      expect(parseWorksQuery(serializeWorksQuery(state))).toEqual(state);
    }
  });
});

describe("updateWorksState", () => {
  const onPage4: WorksState = { ...defaultWorksState, page: 4 };

  it("returns to page 1 when the list changes", () => {
    expect(updateWorksState(onPage4, { q: "Example" }).page).toBe(1);
    expect(updateWorksState(onPage4, { status: "all" }).page).toBe(1);
    expect(updateWorksState(onPage4, { pageSize: 100 }).page).toBe(1);
    expect(updateWorksState(onPage4, { download: "none" }).page).toBe(1);
  });

  it("keeps the page when only the drawer changes", () => {
    expect(updateWorksState(onPage4, { work: "RJ01000001" }).page).toBe(4);
  });

  it("takes the new sort's default order", () => {
    expect(updateWorksState(defaultWorksState, { sort: "updated" }).order).toBe("desc");
    expect(updateWorksState({ ...defaultWorksState, sort: "updated", order: "desc" }, { sort: "title" }).order).toBe(
      "asc",
    );
  });

  it("keeps an explicit page", () => {
    expect(updateWorksState(onPage4, { page: 5 }).page).toBe(5);
  });
});

describe("worksApiQuery", () => {
  it("sends only what differs from the server defaults", () => {
    expect(worksApiQuery(defaultWorksState)).toEqual({ page: 1, pageSize: 50 });
    expect(
      worksApiQuery({ ...defaultWorksState, q: " Example ", status: "removed", sort: "updated", order: "desc" }),
    ).toEqual({ page: 1, pageSize: 50, q: "Example", status: "removed", sort: "updated" });
    expect(worksApiQuery({ ...defaultWorksState, download: "complete" })).toEqual({
      page: 1,
      pageSize: 50,
      download: "complete",
    });
  });
});

describe("worksFilterKey", () => {
  it("follows the filters, not the order, the page, or the open work", () => {
    const state = { ...defaultWorksState, q: "Example" };
    const key = worksFilterKey(state);
    expect(worksFilterKey({ ...state, q: " Example ", sort: "size", order: "desc", page: 3, work: "RJ01000001" })).toBe(
      key,
    );
    expect(worksFilterKey({ ...state, type: "Voice" })).not.toBe(key);
    expect(worksFilterKey({ ...state, circle: "Voice" })).not.toBe(worksFilterKey({ ...state, type: "Voice" }));
  });
});

describe("pagerItems", () => {
  it("lists every page when there are few", () => {
    expect(pagerItems(1, 1)).toEqual([1]);
    expect(pagerItems(2, 5)).toEqual([1, 2, 3, 4, 5]);
  });

  it("shows gaps around the current page", () => {
    expect(pagerItems(10, 20)).toEqual([1, "gap", 9, 10, 11, "gap", 20]);
    expect(pagerItems(1, 20)).toEqual([1, 2, "gap", 20]);
    expect(pagerItems(20, 20)).toEqual([1, "gap", 19, 20]);
  });

  it("shows a single hidden page instead of a gap", () => {
    expect(pagerItems(4, 20)).toEqual([1, 2, 3, 4, 5, "gap", 20]);
  });
});
