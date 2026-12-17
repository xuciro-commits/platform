import {
  ArrowPathIcon,
  ArrowTurnDownRightIcon,
  AtSymbolIcon,
  BanknotesIcon,
  Bars3BottomLeftIcon,
  CalculatorIcon,
  CalendarIcon,
  CheckCircleIcon,
  CodeBracketIcon,
  DocumentTextIcon,
  GlobeAltIcon,
  HashtagIcon,
  LinkIcon,
  LockClosedIcon,
  PaperClipIcon,
  PhoneIcon,
  TagIcon,
  UserIcon,
} from "@heroicons/react/24/outline";
import type { Api } from "../host";
import { isCodeField, isEmailField, isPercentField, isPhoneField, isUrlField } from "../semantic";

const provenanceIcons = {
  formula: CalculatorIcon,
  from: ArrowTurnDownRightIcon,
  action: LockClosedIcon,
  live: ArrowPathIcon,
};

export function fieldTypeIcon(field: Api.FieldInfo) {
  if (field.provenance && provenanceIcons[field.provenance]) return provenanceIcons[field.provenance];
  if (field.type === "member") return UserIcon;
  if (field.type === "reference" || field.type === "references" || field.ref || field.refType) return LinkIcon;
  if (field.type === "date" || field.type === "datetime") return CalendarIcon;
  if (field.type === "money") return BanknotesIcon;
  if (field.type === "tags") return TagIcon;
  if (field.type === "choice") return CheckCircleIcon;
  if (field.type === "boolean") return CheckCircleIcon;
  if (field.type === "attachment") return PaperClipIcon;
  if (field.type === "longtext") return DocumentTextIcon;
  if (isPercentField(field) || field.type === "integer" || field.type === "decimal" || field.type === "float" || (field.type as string) === "quantity") {
    return HashtagIcon;
  }
  if (isEmailField(field)) return AtSymbolIcon;
  if (isPhoneField(field)) return PhoneIcon;
  if (isUrlField(field)) return GlobeAltIcon;
  if (isCodeField(field)) return CodeBracketIcon;
  return Bars3BottomLeftIcon;
}
