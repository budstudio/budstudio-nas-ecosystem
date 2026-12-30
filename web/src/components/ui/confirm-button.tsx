import { useEffect, useRef, useState, type ComponentProps } from "react";
import { Loader2Icon } from "lucide-react";
import { Button } from "@/components/ui/button";

type ButtonProps = ComponentProps<typeof Button>;

interface ConfirmButtonProps extends Omit<ButtonProps, "onClick" | "variant"> {
  onConfirm: () => void;
  confirmLabel?: string;
  variant?: ButtonProps["variant"];
  loading?: boolean;
}

/**
 * Two-step destructive action: the first click arms the button, the second
 * click within four seconds performs the action.
 */
export function ConfirmButton({
  onConfirm,
  confirmLabel = "Confirmar?",
  children,
  variant = "outline",
  loading = false,
  disabled,
  ...props
}: ConfirmButtonProps) {
  const [armed, setArmed] = useState(false);
  const timerRef = useRef<number | undefined>(undefined);

  useEffect(() => {
    return () => {
      if (timerRef.current !== undefined) {
        window.clearTimeout(timerRef.current);
      }
    };
  }, []);

  return (
    <Button
      {...props}
      disabled={disabled === true || loading}
      variant={armed ? "destructive" : variant}
      onClick={() => {
        if (armed) {
          setArmed(false);
          if (timerRef.current !== undefined) {
            window.clearTimeout(timerRef.current);
          }
          onConfirm();
          return;
        }
        setArmed(true);
        timerRef.current = window.setTimeout(() => {
          setArmed(false);
        }, 4000);
      }}
    >
      {loading ? (
        <Loader2Icon className="animate-spin" aria-hidden="true" />
      ) : null}
      {armed ? confirmLabel : children}
    </Button>
  );
}
