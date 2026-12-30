import { useEffect, useRef, useState } from "react";
import {
  collection,
  limit,
  onSnapshot,
  orderBy,
  query,
  where,
} from "firebase/firestore";
import { db } from "../lib/firebase";
import type {
  InviteDoc,
  RoomMessage,
  SpaceDoc,
  StrandDoc,
  TimelineEvent,
  UserProfile,
} from "../lib/types";

export function useGlobalRelayData(uid: string | null) {
  const [spaces, setSpaces] = useState<SpaceDoc[]>([]);
  const [invites, setInvites] = useState<InviteDoc[]>([]);
  const [users, setUsers] = useState<UserProfile[]>([]);

  useEffect(() => {
    if (!uid) {
      setSpaces([]);
      setInvites([]);
      setUsers([]);
      return;
    }
    const qSpaces = query(
      collection(db, "spaces"),
      where("memberUids", "array-contains", uid),
      limit(100)
    );
    const onSnapErr = (scope: string) => (err: Error) => {
      console.error(`Firestore listener error (${scope}):`, err);
    };

    const unsubSpaces = onSnapshot(
      qSpaces,
      (snap) => {
        const list = snap.docs.map((d) => ({ id: d.id, ...d.data() } as SpaceDoc));
        list.sort((a, b) => {
          const am = (a.updatedAt as { toMillis?: () => number } | undefined)?.toMillis?.() ?? 0;
          const bm = (b.updatedAt as { toMillis?: () => number } | undefined)?.toMillis?.() ?? 0;
          return bm - am;
        });
        setSpaces(list);
      },
      onSnapErr("spaces")
    );

    const qInvites = query(
      collection(db, "invites"),
      where("toUid", "==", uid),
      limit(50)
    );
    const unsubInvites = onSnapshot(
      qInvites,
      (snap) => {
        const list = snap.docs
          .map((d) => ({ id: d.id, ...d.data() } as InviteDoc))
          .filter((inv) => inv.status === "pending");
        setInvites(list);
      },
      onSnapErr("invites")
    );

    const unsubUsers = onSnapshot(
      query(collection(db, "users"), limit(200)),
      (snap) => {
        setUsers(snap.docs.map((d) => ({ uid: d.id, ...d.data() } as UserProfile)));
      },
      onSnapErr("users")
    );

    return () => {
      unsubSpaces();
      unsubInvites();
      unsubUsers();
    };
  }, [uid]);

  return { spaces, invites, users };
}

export function useSpaceLive(spaceId: string | null, enabled: boolean) {
  const [strands, setStrands] = useState<StrandDoc[]>([]);
  const [events, setEvents] = useState<TimelineEvent[]>([]);
  const [messages, setMessages] = useState<RoomMessage[]>([]);
  const [newBridgeIds, setNewBridgeIds] = useState<Set<string>>(new Set());
  const seenBridges = useRef<Set<string>>(new Set());
  const initialLoad = useRef<string | null>(null);

  useEffect(() => {
    if (!spaceId || !enabled) {
      setStrands([]);
      setEvents([]);
      setMessages([]);
      return;
    }
    initialLoad.current = spaceId;
    seenBridges.current = new Set();
    setNewBridgeIds(new Set());

    const onSnapErr = (scope: string) => (err: Error) => {
      console.error(`Firestore listener error (${scope}):`, err);
    };

    const unsubStrands = onSnapshot(
      collection(db, "spaces", spaceId, "strands"),
      (snap) => {
        const list = snap.docs.map((d) => ({ id: d.id, ...d.data() } as StrandDoc));
        list.sort((a, b) => (a.order ?? 0) - (b.order ?? 0) || a.handle.localeCompare(b.handle));
        setStrands(list);
      },
      onSnapErr("strands")
    );

    const unsubEvents = onSnapshot(
      query(collection(db, "spaces", spaceId, "events"), orderBy("seq", "desc"), limit(300)),
      (snap) => {
        const list = snap.docs.map((d) => ({ id: d.id, ...d.data() } as TimelineEvent));
        const isFirst = initialLoad.current === spaceId;
        const fresh = new Set<string>();
        for (const ev of list) {
          if (ev.type === "bridge") {
            if (!isFirst && !seenBridges.current.has(ev.id)) {
              fresh.add(ev.id);
            }
            seenBridges.current.add(ev.id);
          }
        }
        initialLoad.current = null;
        if (fresh.size > 0) {
          setNewBridgeIds((prev) => new Set([...prev, ...fresh]));
        }
        setEvents(list);
      },
      onSnapErr("events")
    );

    const unsubMsgs = onSnapshot(
      query(
        collection(db, "spaces", spaceId, "messages"),
        orderBy("createdAt", "desc"),
        limit(200)
      ),
      (snap) => {
        setMessages(
          snap.docs.map((d) => ({ id: d.id, ...d.data() } as RoomMessage)).reverse()
        );
      },
      onSnapErr("messages")
    );

    return () => {
      unsubStrands();
      unsubEvents();
      unsubMsgs();
    };
  }, [spaceId, enabled]);

  return { strands, events, messages, newBridgeIds };
}
