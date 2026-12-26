import { useEffect, useRef, useState } from "react";
import { Button, type ButtonProps } from "@/components/ui/button";

interface ConfirmButtonProps extends Omit<ButtonProps, "onClick" | "variant"> {
  onConfirm: () => void;
  confirmLabel?: string;
  variant?: ButtonProps["variant"];
}

/**
 * Two-step destructive action: the first click arms the button, the second
 * click within four seconds performs the action.
 */
export function ConfirmButton({
  onConfirm,
  confirmLabel = "Confirmar?",
  children,
  variant = "danger",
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
      variant={armed ? "danger" : variant}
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
      {armed ? confirmLabel : children}
    </Button>
  );
}
