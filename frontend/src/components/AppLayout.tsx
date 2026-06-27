import { Link, NavLink, Outlet } from "react-router-dom";
import {
  BarChart3,
  CreditCard,
  Home,
  Layers,
  Settings
} from "lucide-react";
import { AccountMenu } from "@/components/AccountMenu";
import { eggsEnabled } from "@/copy/messages";
import { cn } from "@/lib/utils";

const sidebarLinks = [
  { to: "/", label: "Workspace", icon: Home, end: true },
  { to: "/usage", label: "Usage & Dashboard", icon: BarChart3 },
  { to: "/settings", label: "Settings", icon: Settings },
  { to: "/billing", label: "Billing", icon: CreditCard }
] as const;

function SidebarNavLink({
  to,
  label,
  icon: Icon,
  end
}: {
  to: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  end?: boolean;
}) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        cn("app-sidebar-link", isActive && "app-sidebar-link-active")
      }
    >
      <Icon className="size-4 shrink-0" />
      {label}
    </NavLink>
  );
}

export function AppLayout() {
  return (
    <div className="app-shell">
      <aside className="app-sidebar">
        <div className="app-sidebar-brand">
          <Link to="/" className="flex items-center gap-3 group">
            <div className="flex size-9 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-md transition-transform group-hover:scale-105">
              <Layers className="size-5" />
            </div>
            <div>
              <p className="text-base font-bold tracking-tight">DocuMesh</p>
              <p className="text-xs text-muted-foreground">Document intelligence</p>
            </div>
          </Link>
        </div>

        <nav className="app-sidebar-nav">
          <p className="app-sidebar-section">Navigation</p>
          {sidebarLinks.map((link) => (
            <SidebarNavLink key={link.to} {...link} />
          ))}
        </nav>

        {eggsEnabled && (
          <p className="app-sidebar-footer">Made with unstructured love · v0.1.0</p>
        )}
      </aside>

      <div className="app-main">
        <header className="app-header">
          <div className="flex h-14 items-center justify-end px-6">
            <AccountMenu />
          </div>
        </header>

        <main className="app-content">
          <div className="mx-auto max-w-6xl">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  );
}
