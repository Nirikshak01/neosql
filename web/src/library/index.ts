import { openuiLibrary } from "@openuidev/react-ui";
import {
  ConfirmChange,
  EditableTable,
  QueryDetails,
  SourceBadge,
  StatRow,
} from "./components";

export { promptOptions } from "./prompt-options";
export { emberBridge, type PendingEditEvent } from "./bridge";

export const library = openuiLibrary.extend({
  components: {
    add: [StatRow, SourceBadge, QueryDetails, ConfirmChange],
    override: [EditableTable],
  },
});
