import { REGEXP_ONLY_DIGITS } from "input-otp";
import { InputOTP, InputOTPGroup, InputOTPSeparator, InputOTPSlot } from "@/components/ui/input-otp";

type TotpCodeInputProps = {
  id: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  invalid?: boolean;
  describedBy?: string;
};

/**
 * The 6 digit code of an authenticator app, one box per digit. A pasted code
 * or one the phone suggests (autocomplete one-time-code) fills every box. The
 * id goes to the real input, so a <Label htmlFor={id}> names it.
 */
export function TotpCodeInput({ id, value, onChange, disabled, invalid, describedBy }: TotpCodeInputProps) {
  return (
    <InputOTP
      id={id}
      maxLength={6}
      pattern={REGEXP_ONLY_DIGITS}
      inputMode="numeric"
      autoComplete="one-time-code"
      aria-required="true"
      aria-invalid={invalid}
      aria-describedby={describedBy}
      disabled={disabled}
      value={value}
      onChange={onChange}
    >
      <InputOTPGroup>
        {[0, 1, 2].map((i) => (
          <InputOTPSlot key={i} index={i} aria-invalid={invalid} className="size-10 font-mono text-base" />
        ))}
      </InputOTPGroup>
      <InputOTPSeparator />
      <InputOTPGroup>
        {[3, 4, 5].map((i) => (
          <InputOTPSlot key={i} index={i} aria-invalid={invalid} className="size-10 font-mono text-base" />
        ))}
      </InputOTPGroup>
    </InputOTP>
  );
}
