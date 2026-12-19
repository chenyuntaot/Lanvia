const form = document.getElementById("login-form");
const submit = document.getElementById("login-submit");
const feedback = document.getElementById("login-error");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (submit.disabled) return;
  submit.disabled = true;
  submit.textContent = "正在登录…";
  feedback.hidden = true;
  try {
    const response = await fetch("/api/abilo/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: form.elements.username.value,
        password: form.elements.password.value,
      }),
    });
    if (!response.ok) throw new Error((await response.text()).trim() || "登录失败，请稍后再试。");
    form.elements.password.value = "";
    location.reload();
  } catch (error) {
    feedback.textContent = error.message;
    feedback.hidden = false;
    submit.disabled = false;
    submit.textContent = "登录";
    form.elements.password.focus();
  }
});
