// Package grpcclient holds the outbound gRPC clients a Lighthouse service uses
// to call its siblings. Targets come from the [services] config section; an
// empty target leaves the corresponding client nil unless Blade discovery is
// enabled, in which case the service name is resolved from the live registry.
// This matches the C# services' behaviour with a dependency down.
package grpcclient

import (
	"crypto/tls"
	"fmt"
	"net/url"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/discovery"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/grpctls"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// Dial creates a client connection for a fleet target. A scheme decides the
// transport: http/grpc is plaintext (Blade's h2c gateway), https/grpcs is TLS
// with CA validation skipped because fleet certificates are self-signed. A bare
// host:port defaults to TLS, the fleet convention.
// Dial creates a client connection for a fleet target. A scheme decides the
// transport: http/grpc is plaintext (Blade's h2c gateway), https/grpcs is TLS.
// A bare host:port defaults to TLS, the fleet convention. Without files the
// TLS path skips CA validation because fleet certificates are self-signed;
// callers whose peers enforce mutual TLS pass this service's certificate
// material (config.Base.ClientFiles).
func Dial(target string, files ...grpctls.Files) (*grpc.ClientConn, error) {
	address, useTLS := normalize(target, true)
	if address == "" {
		return nil, fmt.Errorf("empty gRPC target")
	}
	var creds credentials.TransportCredentials
	if useTLS {
		if len(files) > 0 && (files[0].CAFile != "" || files[0].CertFile != "" || files[0].KeyFile != "") {
			var err error
			if creds, err = grpctls.Client(files[0]); err != nil {
				return nil, err
			}
		} else {
			creds = credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true})
		}
	} else {
		creds = insecure.NewCredentials()
	}
	return grpc.NewClient(address, grpc.WithTransportCredentials(creds))
}

// normalize splits a target into address and transport.
func normalize(raw string, defaultTLS bool) (string, bool) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return "", defaultTLS
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme == "" {
		return target, defaultTLS
	}
	switch strings.ToLower(parsed.Scheme) {
	case "grpc", "http":
		return parsed.Host, false
	case "grpcs", "https":
		return parsed.Host, true
	default:
		return target, defaultTLS
	}
}

// rewindServices names the fleet services that answer DyRewindService for
// the yearly Rewind aggregation. Keep it in step with the providers that
// register gen.DyRewindServiceServer.
var rewindServices = map[string]struct{}{
	"stargate":   {},
	"sphere":     {},
	"messager":   {},
	"metoer":     {},
	"drive":      {},
	"persona":    {},
	"valve":      {},
	"ideask":     {},
	"flywheel":   {},
	"express":    {},
	"elecpostal": {},
}

// Clients holds the outbound clients. A nil client means the integration is
// disabled or unconfigured; callers must gate the dependent feature.
type Clients struct {
	// Stargate hosts auth, profile, permission, action log and MLS.
	Account     gen.DyAccountServiceClient
	Profile     gen.DyProfileServiceClient
	Permission  gen.DyPermissionServiceClient
	ActionLog   gen.DyActionLogServiceClient
	Realm       gen.DyRealmServiceClient
	Mls         gen.DyMlsServiceClient
	Presence    gen.DyPresenceServiceClient
	DomainBlock gen.DyDomainBlockServiceClient

	// Persona answers stateless AI completions over gRPC.
	Personality gen.DyPersonalityServiceClient
	// Persona is an alias of Personality kept for the LightBeam services,
	// which name the field after the service.
	Persona gen.DyPersonalityServiceClient

	Ring  gen.DyRingServiceClient
	Drive gen.DyFileServiceClient
	// DriveRefs shares the Drive connection and serves the file usage ledger
	// consumers write through (shared/platform/filerefs).
	DriveRefs     gen.DyFileReferenceServiceClient
	Wallet        gen.DyPaymentServiceClient
	WalletChecker gen.DyWalletServiceClient
	Invoice       gen.DyInvoiceServiceClient
	Subs          gen.DySubscriptionServiceClient
	Merch         gen.DyMerchantServiceClient
	Dev           gen.DyCustomAppServiceClient
	Blade         gen.WebSocketServiceClient

	// Valve owns workspaces and quota; Flywheel owns blob quota. Only the
	// LightBeam services consume these.
	Workspace     gen.DyWorkspaceServiceClient
	ValveQuota    gen.DyQuotaServiceClient
	FlywheelQuota gen.DyQuotaServiceClient

	// User-content source reads for Persona's opted-in personalization.
	UserPosts  gen.DyUserPostServiceClient
	UserChats  gen.DyUserChatServiceClient
	UserEmails gen.DyUserEmailServiceClient

	// Sphere is only configured in the Messager service.
	Posts        gen.DyPostServiceClient
	Publishers   gen.DyPublisherServiceClient
	Surveys      gen.DySurveyServiceClient
	Stickers     gen.DyStickerServiceClient
	Autocomplete gen.DyAutocompletionServiceClient
	WebReader    gen.DyWebReaderServiceClient
	Embeddings   gen.DyEmbeddingServiceClient

	// Rewind holds one DyRewindServiceClient per fleet service that answers
	// the yearly Rewind aggregation, keyed by the fleet service name. A
	// service missing from the map was not configured (and was not
	// discoverable), and its key is simply absent from a rewind document.
	Rewind map[string]gen.DyRewindServiceClient

	conns []*grpc.ClientConn
}

// Targets is the [services] configuration a caller passes in.
type Targets struct {
	Stargate   string
	Pulsar     string
	Persona    string
	Sphere     string
	Messager   string
	Metoer     string
	Valve      string
	Ideask     string
	Flywheel   string
	Express    string
	Elecpostal string
	Ring       string
	Drive      string
	Wallet     string
	Develop    string
	Blade      string
	// TLS is this service's fleet gRPC certificate material. An empty CA file
	// keeps the fleet convention of skipping server validation.
	TLS grpctls.Files
}

// FleetOptions switches the client wiring for deployments where some gRPC
// contracts are served by a different host than the C# fleet assumed. The
// zero value keeps the Lighthouse wiring.
type FleetOptions struct {
	// WalletFromStargate wires the payment/wallet clients from the Stargate
	// connection instead of the [services.wallet] target: Stargate hosts the
	// former Passport and Wallet surfaces.
	WalletFromStargate bool
	// PresenceFromStargate wires the presence client from the Stargate
	// connection instead of the [services.pulsar] target.
	PresenceFromStargate bool
}

// An Option mutates FleetOptions.
type Option func(*FleetOptions)

// WithWalletFromStargate wires the wallet clients from Stargate.
func WithWalletFromStargate() Option {
	return func(o *FleetOptions) { o.WalletFromStargate = true }
}

// WithPresenceFromStargate wires the presence client from Stargate.
func WithPresenceFromStargate() Option {
	return func(o *FleetOptions) { o.PresenceFromStargate = true }
}

// New creates clients only for configured targets. Empty targets leave the
// corresponding client nil, which disables that integration. Use
// NewWithResolver when Blade discovery is enabled.
func New(targets Targets) (*Clients, error) {
	return NewWithResolver(targets, nil)
}

// NewWithResolver creates clients for every fleet service. With a resolver,
// each connection targets blade:///<service> and follows the live registry;
// the static target becomes the fallback while a service has no registration.
// A resolver therefore makes an empty [services] target usable: the service is
// discovered at connect time instead of being disabled.
func NewWithResolver(targets Targets, resolver *discovery.Resolver, opts ...Option) (*Clients, error) {
	fleet := &FleetOptions{}
	for _, apply := range opts {
		apply(fleet)
	}
	clients := &Clients{}
	if resolver != nil {
		discovery.RegisterResolver(resolver)
	}
	dial := func(service, target string, defaultTLS bool) (*grpc.ClientConn, error) {
		address, useTLS := normalize(target, defaultTLS)
		if resolver != nil {
			address = discovery.Target(service)
		}
		if address == "" {
			return nil, nil
		}
		if discovery.IsTarget(address) && resolver == nil {
			return nil, fmt.Errorf("dial %s: service discovery is not configured", service)
		}
		var creds credentials.TransportCredentials
		if useTLS {
			var err error
			creds, err = grpctls.Client(targets.TLS)
			if err != nil {
				return nil, fmt.Errorf("dial %s: %w", service, err)
			}
		} else {
			creds = insecure.NewCredentials()
		}
		conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(creds))
		if err != nil {
			return nil, fmt.Errorf("dial %s: %w", target, err)
		}
		clients.conns = append(clients.conns, conn)
		if _, answers := rewindServices[service]; answers {
			if clients.Rewind == nil {
				clients.Rewind = map[string]gen.DyRewindServiceClient{}
			}
			clients.Rewind[service] = gen.NewDyRewindServiceClient(conn)
		}
		return conn, nil
	}

	if conn, err := dial("stargate", targets.Stargate, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Account = gen.NewDyAccountServiceClient(conn)
		clients.Permission = gen.NewDyPermissionServiceClient(conn)
		clients.ActionLog = gen.NewDyActionLogServiceClient(conn)
		clients.Mls = gen.NewDyMlsServiceClient(conn)
		// Stargate also owns the profile, realm and domain-block services the
		// fleet used to dial Passport for.
		clients.Profile = gen.NewDyProfileServiceClient(conn)
		clients.Realm = gen.NewDyRealmServiceClient(conn)
		clients.DomainBlock = gen.NewDyDomainBlockServiceClient(conn)
		clients.Invoice = gen.NewDyInvoiceServiceClient(conn)
		// Deployments where Stargate hosts the former Passport/Wallet and
		// presence surfaces wire those clients from this connection.
		if fleet.PresenceFromStargate {
			clients.Presence = gen.NewDyPresenceServiceClient(conn)
		}
		if fleet.WalletFromStargate {
			clients.Wallet = gen.NewDyPaymentServiceClient(conn)
			clients.WalletChecker = gen.NewDyWalletServiceClient(conn)
			clients.Subs = gen.NewDySubscriptionServiceClient(conn)
			clients.Merch = gen.NewDyMerchantServiceClient(conn)
		}
	}
	// Pulsar owns live presence activities. Its gRPC listener is h2c inside the
	// fleet network, so the transport is explicit rather than the TLS default.
	if conn, err := dial("pulsar", targets.Pulsar, false); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Presence = gen.NewDyPresenceServiceClient(conn)
	}
	// Persona is an internal fleet service; a deployment that terminates its
	// gRPC listener in plaintext uses an http:// target, exactly like Pulsar.
	if conn, err := dial("persona", targets.Persona, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Personality = gen.NewDyPersonalityServiceClient(conn)
		clients.Persona = clients.Personality
	}
	if conn, err := dial("ring", targets.Ring, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Ring = gen.NewDyRingServiceClient(conn)
	}
	// Messager owns the chat content source read and answers the yearly
	// Rewind aggregation.
	if conn, err := dial("messager", targets.Messager, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.UserChats = gen.NewDyUserChatServiceClient(conn)
	}
	// Elecpostal owns the email content source read and answers rewind.
	if conn, err := dial("elecpostal", targets.Elecpostal, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.UserEmails = gen.NewDyUserEmailServiceClient(conn)
	}
	// Metoer and the remaining LightBeam services currently only answer the
	// yearly Rewind aggregation over DyRewindService; their rewind clients
	// are wired inside dial. Persona is dialed above and gains its rewind
	// client there.
	for _, target := range []struct {
		service string
		addr    string
	}{
		{"metoer", targets.Metoer},
		{"ideask", targets.Ideask},
		{"express", targets.Express},
	} {
		if _, err := dial(target.service, target.addr, true); err != nil {
			return nil, err
		}
	}
	// Valve and Flywheel are dialed separately: besides the rewind client the
	// LightBeam services consume the workspace and quota clients.
	if conn, err := dial("valve", targets.Valve, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Workspace = gen.NewDyWorkspaceServiceClient(conn)
		clients.ValveQuota = gen.NewDyQuotaServiceClient(conn)
	}
	if conn, err := dial("flywheel", targets.Flywheel, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.FlywheelQuota = gen.NewDyQuotaServiceClient(conn)
	}
	if conn, err := dial("drive", targets.Drive, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Drive = gen.NewDyFileServiceClient(conn)
		clients.DriveRefs = gen.NewDyFileReferenceServiceClient(conn)
	}
	if conn, err := dial("wallet", targets.Wallet, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Wallet = gen.NewDyPaymentServiceClient(conn)
		clients.Subs = gen.NewDySubscriptionServiceClient(conn)
		clients.Merch = gen.NewDyMerchantServiceClient(conn)
	}
	if conn, err := dial("develop", targets.Develop, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Dev = gen.NewDyCustomAppServiceClient(conn)
	}
	// Blade serves TLS like the rest of the fleet; a bare target keeps TLS and
	// an explicit http:// scheme selects the plaintext h2c path for older
	// deployments. Discovery keeps that transport choice while the address
	// follows the registry.
	if conn, err := dial("blade", targets.Blade, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Blade = gen.NewWebSocketServiceClient(conn)
	}
	if conn, err := dial("sphere", targets.Sphere, true); err != nil {
		return nil, err
	} else if conn != nil {
		clients.Posts = gen.NewDyPostServiceClient(conn)
		clients.UserPosts = gen.NewDyUserPostServiceClient(conn)
		clients.Publishers = gen.NewDyPublisherServiceClient(conn)
		clients.Surveys = gen.NewDySurveyServiceClient(conn)
		clients.Stickers = gen.NewDyStickerServiceClient(conn)
		clients.Autocomplete = gen.NewDyAutocompletionServiceClient(conn)
		clients.WebReader = gen.NewDyWebReaderServiceClient(conn)
		clients.Embeddings = gen.NewDyEmbeddingServiceClient(conn)
	}
	return clients, nil
}

// Close closes every dialed connection.
func (c *Clients) Close() {
	if c == nil {
		return
	}
	for _, conn := range c.conns {
		_ = conn.Close()
	}
	c.conns = nil
}
