import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { LoginPage } from "./pages/LoginPage";
import { HomePage } from "./pages/HomePage";
import { UsagePage } from "./pages/UsagePage";
import { DocumentPage } from "./pages/DocumentPage";
import { SettingsPage } from "./pages/SettingsPage";
import { BillingPage } from "./pages/BillingPage";
import { AppLayout } from "@/components/AppLayout";
import { getToken } from "./api/client";

export function App() {
  const location = useLocation();
  const token = getToken();
  const isAuthRoute = location.pathname === "/login" || location.pathname === "/register";

  if (!token && !isAuthRoute) {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  }

  if (token && isAuthRoute) {
    return <Navigate to="/" replace />;
  }

  return (
    <Routes>
      <Route path="/login" element={<LoginPage mode="login" />} />
      <Route path="/register" element={<LoginPage mode="register" />} />
      <Route path="/" element={<AppLayout />}>
        <Route index element={<HomePage />} />
        <Route path="usage" element={<UsagePage />} />
        <Route path="documents/:id" element={<DocumentPage />} />
        <Route path="settings" element={<SettingsPage />} />
        <Route path="billing" element={<BillingPage />} />
        <Route path="upload" element={<Navigate to="/" replace />} />
        <Route path="documents" element={<Navigate to="/" replace />} />
        <Route path="search" element={<Navigate to="/" replace />} />
        <Route path="dashboard" element={<Navigate to="/usage" replace />} />
      </Route>
    </Routes>
  );
}
