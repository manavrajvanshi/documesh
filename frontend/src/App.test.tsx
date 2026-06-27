import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "./App";

function renderApp(initialPath: string) {
  localStorage.setItem("documesh_token", "test-token");
  localStorage.setItem("documesh_email", "alan@turing");
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } }
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialPath]}>
        <App />
      </MemoryRouter>
    </QueryClientProvider>
  );
}

describe("App routing", () => {
  it("renders workspace shell at / when authed", () => {
    renderApp("/");
    expect(screen.getByText("DocuMesh")).toBeTruthy();
    expect(screen.getByText("Navigation")).toBeTruthy();
    expect(screen.getByRole("heading", { name: "Your corpus" })).toBeTruthy();
  });

  it("renders usage page at /usage when authed", () => {
    renderApp("/usage");
    expect(screen.getByRole("heading", { name: "Usage & Dashboard" })).toBeTruthy();
  });
});
