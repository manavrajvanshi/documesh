import { FormEvent, useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Save, Settings } from "lucide-react";
import { api } from "@/api/client";
import type { LLMSettings } from "@/api/types";
import { KeyValueGrid } from "@/components/KeyValueGrid";
import { PageHeader } from "@/components/PageHeader";
import { QueryState } from "@/components/QueryState";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue
} from "@/components/ui/select";
import { copy } from "@/copy/messages";

export function SettingsPage() {
  const queryClient = useQueryClient();
  const settings = useQuery({
    queryKey: ["llm-settings"],
    queryFn: () => api<LLMSettings>("/users/me/llm-settings")
  });
  const [provider, setProvider] = useState("ollama");
  const [apiKey, setApiKey] = useState("");
  const [modelDefault, setModelDefault] = useState("");
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (!settings.data) return;
    setProvider(settings.data.provider);
    setModelDefault(settings.data.model_default ?? "");
  }, [settings.data]);

  async function save(event: FormEvent) {
    event.preventDefault();
    await api("/users/me/llm-settings", {
      method: "PUT",
      body: JSON.stringify({ provider, api_key: apiKey, model_default: modelDefault })
    });
    setSaved(true);
    setApiKey("");
    queryClient.invalidateQueries({ queryKey: ["llm-settings"] });
  }

  return (
    <section>
      <PageHeader
        title="LLM Settings"
        description="Configure your bring-your-own-key provider."
        icon={Settings}
      />
      <Card className="mb-4 shadow-sm">
        <CardHeader className="pb-2">
          <CardTitle className="text-base">Current</CardTitle>
        </CardHeader>
        <CardContent>
          <QueryState isLoading={settings.isLoading} isError={settings.isError}>
            {settings.data && (
              <KeyValueGrid
                items={[
                  { label: "Provider", value: settings.data.provider },
                  { label: "Default model", value: settings.data.model_default || "—" },
                  { label: "API key", value: settings.data.key_preview || "—" }
                ]}
              />
            )}
          </QueryState>
        </CardContent>
      </Card>

      <Card className="shadow-sm">
        <CardHeader className="pb-2">
          <CardTitle className="text-base">Update settings</CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={save} className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="provider">Provider</Label>
              <Select value={provider} onValueChange={(v) => v && setProvider(v)}>
                <SelectTrigger id="provider" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ollama">{copy.ollamaDescription}</SelectItem>
                  <SelectItem value="openai">OpenAI</SelectItem>
                  <SelectItem value="anthropic">Anthropic</SelectItem>
                  <SelectItem value="custom">Custom OpenAI-compatible</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-2">
              <Label htmlFor="api-key">API key</Label>
              <Input
                id="api-key"
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder="Stored encrypted in control plane"
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="model">Default model</Label>
              <Input
                id="model"
                value={modelDefault}
                onChange={(e) => setModelDefault(e.target.value)}
              />
            </div>
            <Button type="submit" className="gap-2">
              <Save className="size-4" />
              Save settings
            </Button>
            {saved && (
              <p className="flex items-center gap-2 text-sm text-muted-foreground">
                <Check className="size-4 text-green-600" />
                Saved. Keys are never returned after save.
              </p>
            )}
          </form>
        </CardContent>
      </Card>
    </section>
  );
}
