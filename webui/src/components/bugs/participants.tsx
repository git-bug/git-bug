import { Link } from "@tanstack/react-router";
import { useLayoutEffect, useRef, useState } from "react";

import { useFragment, type FragmentType } from "@/__generated__/fragment-masking";
import { IDENTITY_SUMMARY_FRAGMENT } from "@/components/shared/comment-card";
import { SectionHeading } from "@/components/shared/section-heading";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";

const VISIBLE_PARTICIPANTS = 20;

interface ParticipantsProps {
  repo: string;
  participants: readonly FragmentType<typeof IDENTITY_SUMMARY_FRAGMENT>[];
}

export function Participants({ repo, participants }: ParticipantsProps) {
  const people = useFragment(IDENTITY_SUMMARY_FRAGMENT, participants);
  const [expanded, setExpanded] = useState(false);
  const firstExtra = useRef<HTMLAnchorElement>(null);
  const visible = expanded ? people : people.slice(0, VISIBLE_PARTICIPANTS);
  const remaining = people.length - visible.length;

  useLayoutEffect(() => {
    if (expanded) firstExtra.current?.focus({ preventScroll: true });
  }, [expanded]);

  return (
    <div>
      <SectionHeading>Participants ({people.length})</SectionHeading>
      <div className="flex flex-wrap gap-1.5">
        {visible.map((person, index) => (
          <Link
            key={person.id}
            ref={index === VISIBLE_PARTICIPANTS ? firstExtra : undefined}
            to="/$repo/user/$id"
            params={{ repo, id: person.humanId }}
            search={{ status: "open", after: "" }}
            title={person.displayName}
          >
            <span className="sr-only">View profile of {person.displayName}</span>
            <Avatar aria-hidden="true" className="size-6">
              <AvatarImage src={person.avatarUrl ?? undefined} alt={person.displayName} />
              <AvatarFallback className="text-[10px]">
                {person.displayName.slice(0, 2).toUpperCase()}
              </AvatarFallback>
            </Avatar>
          </Link>
        ))}
        {remaining > 0 && (
          <Button
            variant="ghost"
            size="xs"
            className="bg-primary/10 text-primary hover:bg-primary/20 hover:text-primary min-w-6 rounded-full border-0 px-1 text-[11px]"
            aria-label={`Show ${remaining} more ${remaining === 1 ? "participant" : "participants"}`}
            onClick={() => setExpanded(true)}
          >
            +{remaining}
          </Button>
        )}
      </div>
    </div>
  );
}
