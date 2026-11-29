import SwiftUI

struct SignInView: View {
    let session: Session
    let link: InvitationLink

    @State private var email = ""
    @State private var password = ""
    @State private var error: String?
    @State private var working = false
    @State private var resetting = false
    @State private var signUp: SignUpView.Start?
    @State private var floatPhase = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var canSignIn: Bool { !working && !trimmed(email).isEmpty && !password.isEmpty }

    var body: some View {
        ScrollView {
            VStack(spacing: 28) {
                letters
                Text("Jak tam to słowo?")
                    .font(.largeTitle.bold())
                    .multilineTextAlignment(.center)
                VStack(spacing: 0) {
                    TextField("E-mail", text: $email)
                        .textContentType(.username)
                        .keyboardType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .padding()
                    Divider().padding(.leading)
                    SecureField("Hasło", text: $password)
                        .textContentType(.password)
                        .onSubmit { if canSignIn { Task { await signIn() } } }
                        .padding()
                }
                .glassEffect(in: .rect(cornerRadius: 22))
                if let error {
                    Text(error)
                        .font(.footnote)
                        .foregroundStyle(.red)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal)
                }
                VStack(spacing: 14) {
                    Button { Task { await signIn() } } label: {
                        Label("Zaloguj się", systemImage: "arrow.right.circle.fill")
                    }
                    .buttonStyle(PrimaryButtonStyle())
                    .disabled(!canSignIn)
                    Button("Nie pamiętasz hasła?") { resetting = true }
                        .font(.subheadline.weight(.semibold))
                }
            }
            .padding(24)
        }
        .fontDesign(.rounded)
        .defaultScrollAnchor(.center)
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .background { backdrop }
        .onAppear {
            guard !reduceMotion else { return }
            withAnimation(.easeInOut(duration: 3.4).repeatForever(autoreverses: true)) {
                floatPhase = true
            }
        }
        .sheet(isPresented: $resetting) {
            PasswordResetView(session: session, email: email)
        }
        // SwiftUI calls the setter with false for each close, also after "Zaloguj się" and "Załóż konto".
        // The setter forgets the token only while the model still shows the sheet, so both buttons keep it.
        .sheet(isPresented: Binding(get: { link.isPresented }, set: { if !$0 && link.isPresented { link.forget() } })) {
            InvitationView(link: link, profile: nil, accepted: {}, signUp: { if let token = link.token { signUp = .invitation(token) }; link.isPresented = false })
        }
        // The sign-up sheet shows only while the invitation sheet does not show.
        // "Anuluj" and a swipe end the sign-up through the setter.
        // An invitation link ends it through `onChange`, because `sheet(item:)` does not call this setter when the getter closes the sheet.
        .sheet(item: Binding(get: { link.isPresented ? nil : signUp }, set: { if $0 == nil { signUp = nil } })) { start in
            SignUpView(session: session, start: start)
        }
        .onChange(of: link.isPresented) { _, shown in if shown { signUp = nil } }
    }

    /// The two letters of the app icon: the Russian Ж and the Polish Ł.
    private var letters: some View {
        HStack(spacing: 14) {
            letter("Ж", color: Theme.accent)
                .rotationEffect(.degrees(floatPhase ? -9 : -5))
                .offset(y: floatPhase ? -12 : -5)
            letter("Ł", color: Theme.idiom)
                .rotationEffect(.degrees(floatPhase ? 9 : 5))
                .offset(y: floatPhase ? 5 : 12)
        }
        .accessibilityHidden(true)
    }

    private func letter(_ text: String, color: Color) -> some View {
        Text(text)
            .font(.system(size: 44, weight: .black, design: .rounded))
            .foregroundStyle(color)
            .frame(width: 84, height: 84)
            .glassEffect(in: .rect(cornerRadius: 24))
    }

    /// System colors over the system background with playful floating sparkles, following light and dark appearance.
    private var backdrop: some View {
        ZStack {
            MeshGradient(
                width: 3, height: 3,
                points: [
                    [0, 0], [0.5, 0], [1, 0],
                    [0, 0.5], [0.65, 0.4], [1, 0.5],
                    [0, 1], [0.5, 1], [1, 1],
                ],
                colors: [
                    Theme.accent.opacity(0.38), Theme.idiom.opacity(0.28), Theme.grammar.opacity(0.26),
                    Theme.gold.opacity(0.16), Theme.accent.opacity(0.20), Theme.idiom.opacity(0.22),
                    Theme.good.opacity(0.14), Theme.accent.opacity(0.12), Theme.flame.opacity(0.20),
                ]
            )
            .background(.background)

            PlayfulBackground(mood: .study)
                .opacity(0.65)
        }
        .ignoresSafeArea()
    }

    private func signIn() async {
        working = true
        defer { working = false }
        do {
            try await session.signIn(email: email, password: password)
        } catch CognitoError.service("UserNotConfirmedException") {
            error = nil
            signUp = .unconfirmed(email: email, password: password)
        } catch {
            self.error = errorMessage(error)
        }
    }
}
