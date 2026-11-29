package grpcapi

import (
	"context"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	appsecrets "github.com/eveyproject/evey/internal/app/secrets"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"google.golang.org/grpc/codes"
)

// secretKeyUnavailableError refuses a secret write while the master key is
// not loaded: the secret is never stored in clear instead.
func secretKeyUnavailableError(ctx context.Context, t *eveyi18n.Translator) error {
	return t.TranslatedError(ctx, codes.FailedPrecondition, "errors.secrets.key_unavailable")
}

// SecretsStatusSource is what GetSystemInfo reads of the secrets encryption.
type SecretsStatusSource interface {
	Status(ctx context.Context) appsecrets.Status
}

func secretsStatusToProto(st appsecrets.Status) *eveyv1.SecretsStatus {
	out := &eveyv1.SecretsStatus{KeyOk: st.KeyOK, KeyError: st.KeyError, KeyId: st.KeyID}
	for _, u := range st.Unreadable {
		out.NeedsReentry = append(out.NeedsReentry, &eveyv1.SecretNeedingReentry{Kind: u.Kind, Ref: u.Ref, Field: u.Field, Label: u.Label})
	}
	return out
}
