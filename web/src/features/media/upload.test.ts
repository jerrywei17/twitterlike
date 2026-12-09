import { describe, expect, it, vi } from "vitest";

import { mediaKindOf, postToStorage, UploadRejectedError } from "./upload";

describe("postToStorage", () => {
  const upload = { uploadUrl: "http://storage.test/media/", formFields: { key: "uploads/1", policy: "p", "x-amz-signature": "s" } };

  it("先放表單欄位，最後放檔案", async () => {
    const fetchFn = vi.fn(async () => new Response(null, { status: 204 }));
    const file = new Blob(["img"], { type: "image/png" });
    await postToStorage(upload, file, fetchFn);

    expect(fetchFn).toHaveBeenCalledOnce();
    const [url, init] = fetchFn.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe(upload.uploadUrl);
    expect(init.method).toBe("POST");
    const form = init.body as FormData;
    expect([...form.keys()]).toEqual(["key", "policy", "x-amz-signature", "file"]);
    expect(form.get("key")).toBe("uploads/1");
    expect(await (form.get("file") as Blob).text()).toBe("img");
  });

  it("物件儲存拒絕時丟出 UploadRejectedError", async () => {
    const fetchFn = vi.fn(async () => new Response("<Error><Code>EntityTooLarge</Code></Error>", { status: 400 }));
    const err = await postToStorage(upload, new Blob(["x"]), fetchFn).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(UploadRejectedError);
    expect((err as UploadRejectedError).status).toBe(400);
  });
});

describe("mediaKindOf", () => {
  it.each([
    [{ type: "image/png", name: "a.png" }, "image"],
    [{ type: "image/gif", name: "a.gif" }, "gif"],
    [{ type: "video/mp4", name: "a.mp4" }, "video"],
    [{ type: "video/quicktime", name: "IMG_1.MOV" }, "video"],
    [{ type: "", name: "clip.MKV" }, "video"],
    [{ type: "", name: "anim.gif" }, "gif"],
    [{ type: "", name: "photo.jpeg" }, "image"],
    [{ type: "", name: "notes.txt" }, null],
    [{ type: "text/plain", name: "a.mp4" }, null],
    [{ type: "video/x-msvideo", name: "a.avi" }, null],
  ] as const)("%o → %s", (file, want) => {
    expect(mediaKindOf(file)).toBe(want);
  });
});
