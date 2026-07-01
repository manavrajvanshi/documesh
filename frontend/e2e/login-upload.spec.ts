import { expect, test } from "@playwright/test";

test.describe("login upload list", () => {
  test("registers, uploads a file, and sees it in the corpus list", async ({ page }) => {
    const email = `e2e-${Date.now()}@example.com`;
    const password = "password12345";

    await page.goto("/register");
    await page.getByLabel("Email").fill(email);
    await page.getByLabel("Password").fill(password);
    await page.getByRole("button", { name: "Register" }).click();

    await expect(page.getByRole("heading", { name: "Your corpus" })).toBeVisible({ timeout: 15_000 });

    await page.setInputFiles('input[type="file"]', {
      name: "sample.txt",
      mimeType: "text/plain",
      buffer: Buffer.from("playwright upload sample content")
    });

    await expect(page.getByText("sample.txt")).toBeVisible({ timeout: 30_000 });
  });
});
