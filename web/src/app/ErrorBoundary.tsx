import React from "react";

interface Props {
  children: React.ReactNode;
  onRegenerate?: () => void;
}

interface State {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<Props, State> {
  constructor(props: Props) {
    super(props);
    this.state = { hasError: false, message: "" };
  }

  static getDerivedStateFromError(error: Error): State {
    return { hasError: true, message: error.message || "Failed to render screen" };
  }

  componentDidUpdate(prevProps: Props) {
    if (prevProps.children !== this.props.children && this.state.hasError) {
      this.setState({ hasError: false, message: "" });
    }
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="ember-error-card" role="alert">
          <div className="ember-error-title">Could not render this view</div>
          <p className="ember-error-msg">{this.state.message}</p>
          {this.props.onRegenerate && (
            <button
              type="button"
              className="ember-btn-primary"
              onClick={() => {
                this.setState({ hasError: false, message: "" });
                this.props.onRegenerate?.();
              }}
            >
              Regenerate
            </button>
          )}
        </div>
      );
    }
    return this.props.children;
  }
}
