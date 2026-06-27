import { FormEvent, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Globe, Layers, LogIn, Terminal, UserPlus } from "lucide-react";
import { login, register, setToken } from "@/api/client";
import { setEmail as persistEmail } from "@/lib/auth";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { copy } from "@/copy/messages";

export function LoginPage({ mode }: { mode: "login" | "register" }) {
  const [email, setEmail] = useState("alan@turing");
  const [password, setPassword] = useState("engima");
  const [error, setError] = useState("");
  const navigate = useNavigate();

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setError("");
    try {
      const tokens = mode === "login" ? await login(email, password) : await register(email, password);
      if (!tokens?.access_token) {
        setError(copy.loginFailure);
        return;
      }
      try {
        setToken(tokens.access_token);
        persistEmail(email);
      } catch {
        setError("Could not save your session. Check browser storage settings and try again.");
        return;
      }
      navigate("/", { replace: true });
    } catch (err) {
      const message = err instanceof Error ? err.message : copy.loginFailure;
      setError(message === "invalid credentials" ? copy.loginFailure : message);
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-muted/30 px-4">
      <div className="w-full max-w-md space-y-6">
        <div className="flex flex-col items-center gap-3 text-center">
          <div className="flex size-12 items-center justify-center rounded-2xl bg-primary text-primary-foreground shadow-lg">
            <Layers className="size-6" />
          </div>
          <div>
            <h1 className="text-2xl font-bold tracking-tight">DocuMesh</h1>
            <p className="text-sm text-muted-foreground">Turn messy documents into structured data</p>
          </div>
        </div>

        <Card className="shadow-lg">
          <CardHeader>
            <CardTitle>{mode === "login" ? "Welcome back" : "Create account"}</CardTitle>
            <CardDescription>
              {mode === "login" ? "Sign in to your workspace." : "Get started with a free account."}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <form onSubmit={onSubmit} className="space-y-4">
              <div className="space-y-2">
                <Label htmlFor="email">Email</Label>
                <Input id="email" value={email} onChange={(e) => setEmail(e.target.value)} />
              </div>
              <div className="space-y-2">
                <Label htmlFor="password">Password</Label>
                <Input
                  id="password"
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
              </div>
              {error && <p className="text-sm text-destructive">{error}</p>}
              <Button type="submit" className="w-full gap-2">
                {mode === "login" ? <LogIn className="size-4" /> : <UserPlus className="size-4" />}
                {mode === "login" ? "Log in" : "Register"}
              </Button>
            </form>
            <p className="text-center text-sm text-muted-foreground">
              {mode === "login" ? "Need an account? " : "Already registered? "}
              <Link
                to={mode === "login" ? "/register" : "/login"}
                className="font-medium text-primary hover:underline"
              >
                {mode === "login" ? "Register" : "Log in"}
              </Link>
            </p>
            <div className="flex flex-col gap-2">
              <Button variant="secondary" disabled className="gap-2">
                <Globe className="size-4" />
                Continue with Google (stub)
              </Button>
              <Button variant="secondary" disabled className="gap-2">
                <Terminal className="size-4" />
                Continue with GitHub (stub)
              </Button>
            </div>
          </CardContent>
        </Card>
      </div>
    </main>
  );
}
