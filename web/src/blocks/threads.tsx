// Thread blocks: the list, the conversation, details, and starting a new thread. They share the
// selected thread through json-render state at /selection/thread, so a list in one panel drives
// a conversation in another.
//
// The blocks live in their own files so parallel work doesn't collide; this module re-exports
// them so existing imports keep working:
//   threadList.tsx    ThreadList, useSelectedThread, sortByActivity
//   conversation.tsx  Chat, ThreadInfo
//   newThread.tsx     NewThread

export { ThreadList, sortByActivity, useSelectedThread } from "./threadList";
export { Chat, ThreadInfo } from "./conversation";
export { NewThread } from "./newThread";
