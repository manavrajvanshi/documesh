import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, LogOut } from "lucide-react";
import { api, clearToken } from "@/api/client";
import type { Tenant } from "@/api/types";
import { FetchingLoader } from "@/components/FetchingLoader";
import { Button } from "@/components/ui/button";
import { clearEmail, displayNameFromEmail, getEmail, initialsFromEmail } from "@/lib/auth";
import { cn } from "@/lib/utils";

export function AccountMenu() {
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const email = getEmail();

  const tenant = useQuery({
    queryKey: ["tenant"],
    queryFn: () => api<Tenant>("/users/me/tenant")
  });

  useEffect(() => {
    function onPointerDown(event: MouseEvent) {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, []);

  function logout() {
    clearToken();
    clearEmail();
    navigate("/login", { replace: true });
  }

  const name = email ? displayNameFromEmail(email) : "Account";
  const initials = email ? initialsFromEmail(email) : "?";

  return (
    <div ref={rootRef} className="relative">
      <button
        type="button"
        onClick={() => setOpen((value) => !value)}
        className={cn(
          "flex items-center gap-2 rounded-xl border bg-card px-2 py-1.5 text-left shadow-sm transition-colors hover:bg-accent",
          open && "border-primary/40 bg-accent"
        )}
      >
        <div className="flex size-9 items-center justify-center rounded-full bg-primary text-sm font-bold text-primary-foreground">
          {initials}
        </div>
        <div className="hidden min-w-0 sm:block">
          <p className="truncate text-sm font-semibold leading-tight">{name}</p>
          <p className="truncate text-xs text-muted-foreground">
            {tenant.data?.tier ?? "…"} tenant
          </p>
        </div>
        <ChevronDown className={cn("size-4 text-muted-foreground transition-transform", open && "rotate-180")} />
      </button>

      {open && (
        <div className="absolute right-0 z-50 mt-2 w-72 rounded-xl border bg-card p-4 shadow-lg">
          <div className="flex items-center gap-3 border-b pb-3">
            <div className="flex size-11 items-center justify-center rounded-full bg-primary text-base font-bold text-primary-foreground">
              {initials}
            </div>
            <div className="min-w-0">
              <p className="truncate font-semibold">{name}</p>
              <p className="truncate text-sm text-muted-foreground">{email || "Signed in"}</p>
            </div>
          </div>

          <div className="space-y-2 py-3 text-sm">
            {tenant.isLoading ? (
              <FetchingLoader compact label="Fetching tenant…" />
            ) : tenant.data ? (
              <>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Tenant</span>
                  <span className="truncate font-medium">{tenant.data.tier}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Status</span>
                  <span className="truncate font-medium capitalize">{tenant.data.status}</span>
                </div>
                <div className="flex justify-between gap-3">
                  <span className="text-muted-foreground">Bucket</span>
                  <span className="truncate font-medium">{tenant.data.bucket}</span>
                </div>
              </>
            ) : (
              <p className="text-muted-foreground">Could not load tenant info.</p>
            )}
          </div>

          <Button variant="outline" className="w-full gap-2" onClick={logout}>
            <LogOut className="size-4" />
            Log out
          </Button>
        </div>
      )}
    </div>
  );
}
