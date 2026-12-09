import { test, expect } from "@playwright/test";

test("demo -> tap chip -> table renders -> pin -> edit cell -> confirm -> applied", async ({ page }) => {
  await page.goto("/");

  // Empty state shows connected source and chips
  await expect(page.getByText("Talk to demo.")).toBeVisible();
  const ordersChip = page.getByRole("button", { name: /Recent orders/i });
  await expect(ordersChip).toBeVisible();

  // Tap chip -> table renders
  await ordersChip.click();
  await expect(page.locator("table")).toBeVisible({ timeout: 10_000 });

  // Pin view -> appears in left rail
  await page.getByRole("button", { name: "Pin" }).click();
  await expect(page.getByText("Pinned to dashboard")).toBeVisible();

  // Switch to Edit customers chip / Edit data
  await page.getByRole("button", { name: /Edit data/i }).click();
  const firstEditableCell = page.locator(".ember-table tbody tr:first-child td:nth-child(3)");
  await expect(firstEditableCell).toBeVisible({ timeout: 10_000 });
  await firstEditableCell.click();

  const cellInput = page.locator(".ember-cell-input");
  await cellInput.fill("updated@example.com");
  await cellInput.press("Enter");

  // Sticky pending bar -> Review & Apply -> ConfirmChange sheet -> Apply
  await expect(page.getByText(/change.*pending/i)).toBeVisible();
  await page.getByRole("button", { name: /Review & Apply/i }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.getByRole("button", { name: /^Apply$/i }).click();

  // Applied toast visible
  await expect(page.getByText(/Applied 1 change/i)).toBeVisible();
});
