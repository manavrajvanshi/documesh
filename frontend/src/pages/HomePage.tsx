import { Home } from "lucide-react";
import { DocumentList } from "@/components/DocumentList";
import { DocumentUpload } from "@/components/DocumentUpload";
import { PageHeader } from "@/components/PageHeader";
import { SearchPanel } from "@/components/SearchPanel";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";

export function HomePage() {
  return (
    <section className="space-y-6">
      <PageHeader
        title="Your corpus"
        description="Search, upload, and browse your documents."
        icon={Home}
      />

      <Card className="shadow-sm">
        <CardHeader className="pb-2">
          <CardTitle className="text-base">Search</CardTitle>
        </CardHeader>
        <CardContent>
          <SearchPanel />
        </CardContent>
      </Card>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card className="shadow-sm">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Upload</CardTitle>
          </CardHeader>
          <CardContent>
            <DocumentUpload compact />
          </CardContent>
        </Card>

        <Card className="shadow-sm lg:col-span-1">
          <CardHeader className="pb-2">
            <CardTitle className="text-base">Documents</CardTitle>
          </CardHeader>
          <CardContent>
            <DocumentList />
          </CardContent>
        </Card>
      </div>
    </section>
  );
}
