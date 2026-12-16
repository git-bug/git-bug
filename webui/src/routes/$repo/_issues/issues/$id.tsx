import { useReadQuery } from "@apollo/client/react";
import { createFileRoute, Link } from "@tanstack/react-router";
import { formatDistanceToNow } from "date-fns";

import { EntityType } from "@/__generated__/enums";
import { ActivityGap } from "@/components/bugs/activity-gap";
import { CommentBox } from "@/components/bugs/comment-box";
import { BUG_DETAIL_QUERY, loadIssue, useIssueDetail } from "@/components/bugs/issue-detail";
import { LabelEditor } from "@/components/bugs/label-editor";
import { Participants } from "@/components/bugs/participants";
import { Timeline } from "@/components/bugs/timeline";
import { TitleEditor } from "@/components/bugs/title-editor";
import { EmptyState } from "@/components/shared/empty-state";
import { StatusBadge } from "@/components/shared/status-badge";
import { BackLink } from "@/components/ui/back-link";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { useEntitiesChanged, useRefetch } from "@/lib/live-updates";
import { usePageTitle } from "@/lib/page-title";

export const Route = createFileRoute("/$repo/_issues/issues/$id")({
  component: RouteComponent,
  pendingComponent: BugDetailSkeleton,
  loader: ({ context: { client }, params: { repo, id } }) => loadIssue(client, repo, id),
});

function RouteComponent() {
  const { repo, id } = Route.useParams();
  return <IssueDetail key={`${repo}:${id}`} repo={repo} id={id} />;
}

function IssueDetail({ repo, id }: { repo: string; id: string }) {
  const { labelsRef } = Route.useRouteContext();
  const initial = Route.useLoaderData();
  const { bug, activity } = useIssueDetail(repo, id, initial);
  const { data: labelsData } = useReadQuery(labelsRef);
  const validLabels = labelsData?.repository?.validLabels.nodes ?? [];

  usePageTitle(bug ? `${bug.title} · Issues` : "Issue not found");
  const refetch = useRefetch(BUG_DETAIL_QUERY);
  useEntitiesChanged(repo, EntityType.Bug, bug ? [bug.id] : [], refetch);
  // the names and avatars it shows, of every identity it may show
  useEntitiesChanged(repo, EntityType.Identity, bug ? null : [], refetch);

  if (!bug) {
    return <EmptyState className="py-16">Issue not found.</EmptyState>;
  }

  return (
    <div key={bug.id}>
      <BackLink to="/$repo/issues" params={{ repo }} search={{ q: "status:open", after: "" }}>
        Back to issues
      </BackLink>

      <div className="mb-3">
        <TitleEditor bugPrefix={bug.humanId} title={bug.title} humanId={bug.humanId} repo={repo} />
      </div>

      <div className="text-muted-foreground mb-4 flex flex-wrap items-center gap-x-3 gap-y-2 text-sm wrap-anywhere md:mb-6">
        <StatusBadge status={bug.status} />
        <span>
          <Link
            to="/$repo/user/$id"
            params={{ repo, id: bug.author.humanId }}
            search={{ status: "open" as const, after: "" }}
            className="text-foreground font-medium hover:underline"
          >
            {bug.author.displayName}
          </Link>{" "}
          opened this issue {formatDistanceToNow(new Date(bug.createdAt), { addSuffix: true })}
        </span>
      </div>

      <Separator className="mb-4 md:mb-6" />

      <div className="grid grid-cols-1 gap-5 md:grid-cols-[minmax(0,1fr)_14rem] md:gap-8">
        {/* Keep labels and participants within reach above long threads on phones. */}
        <aside
          aria-label="Issue details"
          className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 md:col-start-2 md:row-start-1 md:block md:space-y-6"
        >
          <LabelEditor
            bugPrefix={bug.humanId}
            currentLabels={bug.labels}
            repo={repo}
            validLabels={validLabels}
          />

          <Separator className="hidden md:block" />

          <Participants repo={repo} participants={bug.participants.nodes} />
        </aside>

        {/* Expanding activity should not anchor the viewport to the comment box below it. */}
        <div className="min-w-0 space-y-4 [overflow-anchor:none]">
          <Timeline
            repo={repo}
            timeline={bug.timeline}
            pagination={{
              opening: bug.opening,
              totalCount: bug.timeline.totalCount,
              gap: activity.hidden > 0 ? <ActivityGap {...activity} /> : null,
            }}
          />
          <CommentBox bugPrefix={bug.humanId} bugStatus={bug.status} repo={repo} />
        </div>
      </div>
    </div>
  );
}

function BugDetailSkeleton() {
  return (
    <div className="space-y-4">
      <Skeleton className="h-8 w-2/3" />
      <Skeleton className="h-4 w-1/3" />
      <Separator />
      <div className="grid grid-cols-1 gap-5 md:grid-cols-[minmax(0,1fr)_14rem] md:gap-8">
        <div className="flex-1 space-y-4">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} className="border-border rounded-md border p-4">
              <Skeleton className="mb-3 h-4 w-1/4" />
              <Skeleton className="h-16 w-full" />
            </div>
          ))}
        </div>
        <div className="hidden space-y-3 md:block">
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-4 w-3/4" />
        </div>
      </div>
    </div>
  );
}
