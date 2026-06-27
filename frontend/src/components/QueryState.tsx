import { FetchingLoader } from "@/components/FetchingLoader";

type QueryStateProps = {
  isLoading?: boolean;
  isError?: boolean;
  errorMessage?: string;
  loadingLabel?: string;
  children: React.ReactNode;
};

export function QueryState({ isLoading, isError, errorMessage, loadingLabel, children }: QueryStateProps) {
  if (isLoading) {
    return <FetchingLoader label={loadingLabel} compact />;
  }

  if (isError) {
    return <p className="text-sm text-destructive">{errorMessage ?? "Failed to load data."}</p>;
  }

  return <>{children}</>;
}
