// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { I18nKey, TranslateFn } from './i18n';
import type { ApiErrorCode, ApiErrorReason, FirmwareReport } from './types';

// The reason a speaker gives for a code the user can act on, in the page's language. An
// outage, a timeout or a failure inside the speaker has nothing to add to the fallback.
const REASONS: Partial<Record<ApiErrorCode, I18nKey>> = {
  invalid_request: 'errInvalidRequest',
  not_found: 'errNotFound',
  forbidden: 'errForbidden',
  signature_invalid: 'errSignatureInvalid',
  confirm_required: 'errConfirmRequired',
  not_confirmed: 'errNotConfirmed',
  confirm_superseded: 'errConfirmSuperseded',
  busy: 'errBusy',
  conflict: 'errConflict',
  too_large: 'errTooLarge',
  package_rejected: 'errPackageRejected',
  precondition_failed: 'errPreconditionFailed',
  unsupported: 'errUnsupported',
  unavailable: 'errUnavailable',
  clock_not_set: 'errClockNotSet',
  boot_unconfirmed: 'errBootUnconfirmed',
  storage_full: 'errStorageFull',
  low_memory: 'errLowMemory',
};

// The HTTP status an error carries (an ApiError), if any.
export const statusOf = (err: unknown): number | undefined =>
  typeof err === 'object' && err !== null && 'status' in err && typeof err.status === 'number'
    ? err.status
    : undefined;

// The code an error carries as the speaker sent it, if any.
export const codeOf = (err: unknown): unknown =>
  typeof err === 'object' && err !== null && 'code' in err ? err.code : undefined;

// Whether the speaker itself said no (a 4xx): not an outage, a timeout or a gateway that
// could not reach it.
export function refused(err: unknown): boolean {
  const status = statusOf(err);
  return status !== undefined && status >= 400 && status < 500;
}

// The reason for a code as the speaker sent it: any string, a newer speaker's too.
const REASON_OF = new Map(Object.entries(REASONS));
const reasonOf = (code: string): I18nKey | undefined => REASON_OF.get(code);

// What was wrong with a refused setting, by the reason the speaker sent with it.
const REFUSALS: Record<ApiErrorReason, I18nKey> = {
  name_empty: 'errNameEmpty',
  name_too_long: 'errNameTooLong',
  name_invalid: 'errNameInvalid',
  timezone_unknown: 'errTimezoneUnknown',
};
const REFUSAL_OF = new Map(Object.entries(REFUSALS));

// The translated reason a refused setting carries, if this page knows it.
export function refusalText(err: unknown, t: TranslateFn): string | undefined {
  const reason =
    typeof err === 'object' && err !== null && 'reason' in err ? err.reason : undefined;
  const key = typeof reason === 'string' ? REFUSAL_OF.get(reason) : undefined;
  return key ? t(key) : undefined;
}

// What a failed action says: always the translated `fallback`, followed by the
// translated reason of a refused setting or, without one, of the speaker's error code
// (ADR 0091). The speaker's own English message never reaches the page: a reason this
// page does not know leaves the code's, and a code from a newer speaker, or none from an
// older one, leaves the fallback on its own.
export function failureText(err: unknown, fallback: string, t: TranslateFn): string {
  const refusal = refusalText(err, t);
  if (refusal) return `${fallback} (${refusal})`;
  const code = codeOf(err);
  const key = typeof code === 'string' ? reasonOf(code) : undefined;
  return key ? `${fallback} (${t(key)})` : fallback;
}

type ResultCode = NonNullable<FirmwareReport['reasonCode']>;

const RESULTS: Record<ResultCode, I18nKey> = {
  installed: 'firmwareResultInstalled',
  installed_restarting: 'firmwareResultRestarting',
  installed_unsaved: 'firmwareResultUnsaved',
};
const RESULT_OF = new Map(Object.entries(RESULTS));

// What a firmware report says: an install's result in the page's language by its code,
// else the speaker's own reason (a refusal, or a code from a newer speaker). The error
// behind an unsaved recovery state follows in English: it is the speaker's own.
export function reportReason(report: FirmwareReport, t: TranslateFn): string {
  const key = report.reasonCode === undefined ? undefined : RESULT_OF.get(report.reasonCode);
  if (!key) return report.reason ?? '';
  const text = t(key, { slot: report.slot ?? '', running: report.runningSlot ?? '' });
  return report.reasonDetail ? `${text} (${report.reasonDetail})` : text;
}
