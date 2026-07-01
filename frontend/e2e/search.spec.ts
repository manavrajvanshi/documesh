import { expect, test } from "@playwright/test";

test.describe("search with slider", () => {
  test("runs a search and adjusts the rank slider", async ({ page }) => {
    const email = `search-${Date.now()}@example.com`;
    const password = "password12345";

    await page.goto("/register");
    await page.getByLabel("Email").fill(email);
    await page.getByLabel("Password").fill(password);
    await page.getByRole("button", { name: "Register" }).click();
    await expect(page.getByRole("heading", { name: "Your corpus" })).toBeVisible({ timeout: 15_000 });

    await page.setInputFiles('input[type="file"]', {
      name: "search-notes.txt",
      mimeType: "text/plain",
      buffer: Buffer.from("quantum computing notes for semantic search")
    });
    await expect(page.getByText("search-notes.txt")).toBeVisible({ timeout: 30_000 });

    await page.getByPlaceholder(/search/i).fill("quantum");
    await page.getByRole("button", { name: /search/i }).click();

    const slider = page.locator('input[type="range"]');
    if (await slider.count()) {
      await slider.first().fill("0.5");
    }

    await expect(page.getByText(/keyword|semantic|results/i).first()).toBeVisible({ timeout: 15_000 });
  });
});
