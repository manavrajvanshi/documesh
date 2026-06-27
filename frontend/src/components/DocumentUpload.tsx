import { FormEvent, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { FileUp, Upload } from "lucide-react";
import { api } from "@/api/client";
import { FetchingLoader } from "@/components/FetchingLoader";
import { Button } from "@/components/ui/button";
import { copy } from "@/copy/messages";
import { cn } from "@/lib/utils";

type DocumentUploadProps = {
  compact?: boolean;
  onUploaded?: () => void;
};

export function DocumentUpload({ compact = false, onUploaded }: DocumentUploadProps) {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [message, setMessage] = useState("");
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);

  async function upload(event: FormEvent) {
    event.preventDefault();
    if (!file) return;
    const form = new FormData();
    form.append("file", file);
    setUploading(true);
    setMessage(copy.processing);
    try {
      await api("/documents", { method: "POST", body: form });
      setMessage(copy.uploadSuccess);
      setFile(null);
      if (inputRef.current) inputRef.current.value = "";
      await queryClient.invalidateQueries({ queryKey: ["documents"] });
      onUploaded?.();
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Upload failed");
    } finally {
      setUploading(false);
    }
  }

  function pickFile(next: File | null) {
    setFile(next);
    setMessage("");
  }

  return (
    <form onSubmit={upload} className="space-y-4">
      <div
        className={cn(
          "flex cursor-pointer flex-col items-center justify-center rounded-2xl border-2 border-dashed transition-colors",
          compact ? "px-4 py-8" : "px-6 py-12",
          dragging ? "border-primary bg-primary/5" : "border-border hover:border-primary/50 hover:bg-muted/50",
          file && "border-primary/40 bg-primary/5"
        )}
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          pickFile(e.dataTransfer.files[0] ?? null);
        }}
        onClick={() => inputRef.current?.click()}
      >
        <div className={cn("mb-3 flex items-center justify-center rounded-2xl bg-primary/10 text-primary", compact ? "size-12" : "size-14")}>
          <FileUp className={compact ? "size-6" : "size-7"} />
        </div>
        <p className="text-sm font-medium">{file ? file.name : "Drop a file here, or click to browse"}</p>
        <p className="mt-1 text-xs text-muted-foreground">PDF, DOCX, images, and plain text</p>
        <input
          ref={inputRef}
          type="file"
          className="hidden"
          onChange={(e) => pickFile(e.target.files?.[0] ?? null)}
        />
      </div>

      {uploading ? (
        <FetchingLoader compact label="Uploading your document…" />
      ) : (
        <Button type="submit" disabled={!file} className="gap-2">
          <Upload className="size-4" />
          Upload document
        </Button>
      )}

      {message && !uploading && (
        <p className="rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">{message}</p>
      )}
    </form>
  );
}
